#!/usr/bin/env python3
"""Seed the disposable compose deployment and capture its actual BOM exports.

Uses only the dedicated compose container, synthetic data and disposable credentials. Never point
this script at an organizational DT. Runtime API keys stay in a mode-0600 file
outside the repository. No third-party Python modules required.
"""
import base64
import json
import os
import subprocess
from pathlib import Path
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

BASE = ""
ROOT = Path(__file__).resolve().parents[2]
COMPOSE = ["docker", "compose", "-f", str(ROOT / "tools/dependency-track/compose.yaml")]
FIXTURES = ROOT / "backend/internal/catalog/testdata/dependency-track/5.2.2"
RUNTIME = Path("/tmp/shelfmark-dt-5.2.2/live.json")


def request(method, path, body=None, token=None, key=None, form=False):
    headers = {}
    if token:
        headers["Authorization"] = "Bearer " + token
    if key:
        headers["X-Api-Key"] = key
    if body is not None:
        headers["Content-Type"] = "application/x-www-form-urlencoded" if form else "application/json"
        body = (urllib.parse.urlencode(body) if form else json.dumps(body)).encode()
    req = urllib.request.Request(BASE + path, data=body, headers=headers, method=method)
    try:
        with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=10) as response:
            data = response.read()
            try:
                return json.loads(data), response.headers
            except json.JSONDecodeError:
                return data.decode(), response.headers
    except urllib.error.HTTPError as error:
        # Do not print bodies, tokens or keys when a setup request fails.
        raise RuntimeError(f"{method} {path.split('?')[0]}: HTTP {error.code}") from None


def component(group, name, version, ecosystem="maven"):
    purl = f"pkg:{ecosystem}/{group}/{name}@{version}" if group else f"pkg:{ecosystem}/{name}@{version}"
    return {"type": "library", "bom-ref": purl, "group": group, "name": name, "version": version, "purl": purl}


def generate():
    FIXTURES.mkdir(parents=True, exist_ok=True)
    a = component("org.apache.commons", "commons-lang3", "3.17.0")
    b = component("com.google.guava", "guava", "33.3.1-jre")
    c = component("com.google.guava", "failureaccess", "1.0.2")
    n = component("", "is-number", "7.0.0", "npm")
    for name in ["full-graph", "no-graph", "incomplete-graph", "mixed", "empty"]:
        root = {"type": "application", "bom-ref": "synthetic-root", "group": "com.shelfmark.fixture", "name": "contract-demo", "version": name}
        cs = [] if name == "empty" else [a, b, c] + ([n] if name == "mixed" else [])
        bom = {"bomFormat": "CycloneDX", "specVersion": "1.5", "serialNumber": "urn:uuid:" + str(uuid.uuid5(uuid.NAMESPACE_URL, "shelfmark-dt-" + name)), "version": 1, "metadata": {"component": root}, "components": cs}
        if name not in ["no-graph", "empty"]:
            deps = [{"ref": "synthetic-root", "dependsOn": [a["bom-ref"], b["bom-ref"]] + ([n["bom-ref"]] if name == "mixed" else [])}, {"ref": a["bom-ref"], "dependsOn": []}, {"ref": b["bom-ref"], "dependsOn": [c["bom-ref"]]}]
            if name != "incomplete-graph":
                deps.append({"ref": c["bom-ref"], "dependsOn": []})
            bom["dependencies"] = deps
        (FIXTURES / (name + ".input.json")).write_text(json.dumps(bom, indent=2) + "\n")


def main():
    global BASE
    container_ip = subprocess.check_output(COMPOSE + ["exec", "-T", "api", "hostname", "-i"], text=True).split()[0]
    BASE = "http://" + container_ip + ":8080"
    generate()
    deadline = time.monotonic() + 120
    while True:
        try:
            version, _ = request("GET", "/api/version")
            break
        except (RuntimeError, urllib.error.URLError):
            if time.monotonic() >= deadline:
                raise RuntimeError("DT did not become ready") from None
            time.sleep(1)
    if version.get("version") != "5.2.2":
        raise RuntimeError("Expected DT 5.2.2")
    # The dedicated compose deployment is disposable; its default account is local.
    password = "Shelfmark-local-contract-5.2.2!"
    try:
        token, _ = request("POST", "/api/v1/user/login", {"username": "admin", "password": password}, form=True)
    except RuntimeError:
        request("POST", "/api/v1/user/forceChangePassword", {"username": "admin", "password": "admin", "newPassword": password, "confirmPassword": password}, form=True)
        token, _ = request("POST", "/api/v1/user/login", {"username": "admin", "password": password}, form=True)
    suffix = uuid.uuid4().hex[:8]
    team, _ = request("PUT", "/api/v1/team", {"name": "Shelfmark read contract " + suffix}, token=token)
    request("POST", "/api/v1/permission/VIEW_PORTFOLIO/team/" + team["uuid"], token=token)
    api_key, _ = request("PUT", "/api/v1/team/" + team["uuid"] + "/key", token=token)
    key = api_key["key"]
    openapi, _ = request("GET", "/api/openapi.json")
    # Preserve only the operations used by the adapter, not the entire large spec.
    paths = openapi.get("paths", {})
    contract_paths = {p: {"get": paths[p]["get"]} for p in paths if p in ["/v1/project", "/v1/project/{uuid}", "/v1/bom/cyclonedx/project/{uuid}"]}
    if len(contract_paths) != 3:
        raise RuntimeError("Expected adapter paths in OpenAPI")
    (FIXTURES / "openapi-operations.json").write_text(json.dumps({"info": {k: openapi["info"][k] for k in ["title", "x-server-version"]}, "paths": contract_paths}, indent=2) + "\n")
    try:
        request("PUT", "/api/v1/project", {"name": "Must not be created"}, key=key)
        raise AssertionError("Read-only integration key allowed a write")
    except RuntimeError as error:
        if not str(error).endswith("HTTP 403"):
            raise
    manifest = {"api_url": BASE, "api_key": key, "version": "5.2.2", "projects": []}
    for name in ["full-graph", "no-graph", "incomplete-graph", "mixed", "empty"]:
        project, _ = request("PUT", "/api/v1/project", {"name": "Shelfmark synthetic " + suffix, "version": name}, token=token)
        project_id = project["uuid"]
        body = (FIXTURES / (name + ".input.json")).read_bytes()
        uploaded, _ = request("PUT", "/api/v1/bom", {"project": project_id, "bom": base64.b64encode(body).decode()}, token=token)
        deadline = time.monotonic() + 120
        while True:
            status, _ = request("GET", "/api/v1/bom/token/" + uploaded["token"], token=token)
            if not status["processing"]:
                break
            if time.monotonic() > deadline:
                raise RuntimeError("BOM processing timed out for " + name)
            time.sleep(1)
        exported, _ = request("GET", f"/api/v1/bom/cyclonedx/project/{project_id}?format=json&variant=inventory&version=1.5", key=key)
        if exported.get("specVersion") != "1.5":
            raise RuntimeError("Unexpected export schema")
        (FIXTURES / (name + ".export.json")).write_text(json.dumps(exported, indent=2) + "\n")
        manifest["projects"].append({"name": name, "uuid": project_id, "components": len(exported.get("components", []))})
        print(f"{name}: exported {len(exported.get('components', []))} components", flush=True)
    listed, headers = request("GET", "/api/v1/project?pageNumber=1&pageSize=2&sortName=name&sortOrder=asc", key=key)
    if len(listed) != 2 or int(headers["X-Total-Count"]) < 5:
        raise RuntimeError("Pagination contract mismatch")
    RUNTIME.parent.mkdir(parents=True, exist_ok=True)
    fd = os.open(RUNTIME, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as f:
        json.dump(manifest, f)
    print(f"DT {version['version']}: pagination and VIEW_PORTFOLIO exports verified; runtime manifest: {RUNTIME}")


if __name__ == "__main__":
    main()
