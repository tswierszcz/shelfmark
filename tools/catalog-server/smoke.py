#!/usr/bin/env python3
"""Exercise the real catalogctl and catalog-server with disposable local data."""
import base64
from datetime import datetime, timedelta, timezone
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[2]
WORK = Path(tempfile.mkdtemp(prefix='shelfmark-catalog-smoke-'))
COMPOSE = ['docker', 'compose', '-p', 'shelfmark-catalog-smoke-' + uuid.uuid4().hex[:8], '-f', str(ROOT / 'tools/catalog-server/compose.yaml')]


def main():
    process = None
    log = None
    try:
        subprocess.run(COMPOSE + ['up', '-d', '--wait'], check=True, stdout=subprocess.DEVNULL)
        port = subprocess.check_output(COMPOSE + ['port', 'db', '5432'], text=True).strip().rsplit(':', 1)[1]
        env = {key: value for key, value in os.environ.items() if key in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
        env['CATALOG_DATABASE_URL'] = f'postgres://catalog:local-smoke-only@127.0.0.1:{port}/catalog?sslmode=disable'
        for name in ['catalogctl', 'catalog-server']:
            subprocess.run(['go', 'build', '-o', str(WORK / name), './cmd/' + name], cwd=ROOT / 'backend', check=True)
        def ctl(*args):
            return subprocess.check_output([str(WORK / 'catalogctl'), *args], env=env, text=True)
        def check(condition, message):
            if not condition:
                raise AssertionError(message)
        at = datetime.now(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        ctl('keygen', '-private-file', str(WORK / 'private.pem'), '-public-file', str(WORK / 'public.pem'))
        ctl('import', '-file', str(ROOT / 'tools/catalog-server/seed.proposals.json'), '-by', 'smoke-proposal-import')
        ctl('publish', '-release-id', 'proposals-only', '-key-id', 'smoke-key', '-key-file', str(WORK / 'private.pem'), '-at', at)
        synthetic = {'categories': [{'key': 'public:utility', 'name': 'utility'}], 'proposals': [{'package_key': 'maven:example:fixture', 'category_keys': ['public:utility'], 'evidence': [{'url': 'https://example.test/fixture', 'summary': 'Synthetic test only'}]}]}
        (WORK / 'synthetic.json').write_text(json.dumps(synthetic))
        ctl('import', '-file', str(WORK / 'synthetic.json'), '-by', 'synthetic-author')
        ctl('review', '-package', 'maven:example:fixture', '-generation', '1', '-by', 'synthetic-test-reviewer', '-reason', 'Synthetic test only', '-at', at)
        ctl('publish', '-release-id', 'reviewed-fixture', '-key-id', 'smoke-key', '-key-file', str(WORK / 'private.pem'), '-at', at)
        token_ids = []
        tokens = []
        for name in ['installation-a', 'installation-b']:
            output = ctl('issue-token', '-installation', name, '-expires', (datetime.now(timezone.utc) + timedelta(hours=1)).strftime('%Y-%m-%dT%H:%M:%SZ'), '-token-file', str(WORK / (name + '.token')))
            token_ids.append(output.split()[1])
            token = (WORK / (name + '.token')).read_text().strip()
            check(token not in output, 'Token printed by CLI')
            tokens.append(token)
        with socket.socket() as reserve:
            reserve.bind(('127.0.0.1', 0))
            http_port = reserve.getsockname()[1]
        env['CATALOG_ADDR'] = f'127.0.0.1:{http_port}'
        log = (WORK / 'server.log').open('wb')
        process = subprocess.Popen([str(WORK / 'catalog-server')], env=env, stdout=log, stderr=subprocess.STDOUT)
        base = 'http://' + env['CATALOG_ADDR']
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        def get(path, token='', etag='', expected=200):
            headers = {}
            if token:
                headers['Authorization'] = 'Bearer ' + token
            if etag:
                headers['If-None-Match'] = etag
            try:
                with opener.open(urllib.request.Request(base + path, headers=headers), timeout=5) as response:
                    status, data, result_headers = response.status, response.read(), response.headers
            except urllib.error.HTTPError as error:
                status, data, result_headers = error.code, error.read(), error.headers
            check(status == expected, f'{path}: expected {expected}, received {status}')
            return data, result_headers
        deadline = time.monotonic() + 20
        while True:
            if process.poll() is not None:
                raise AssertionError('Catalog server exited')
            try:
                get('/healthz')
                break
            except urllib.error.URLError:
                if time.monotonic() >= deadline:
                    raise AssertionError('Catalog startup timeout') from None
                time.sleep(0.1)
        latest_path = '/catalog/v1/channels/maven-reviewed/latest'
        latest, headers = get(latest_path, tokens[0])
        other, _ = get(latest_path, tokens[1])
        check(latest == other, 'Per-installation response differs')
        get(latest_path, tokens[0], 'W/' + headers['ETag'], 304)
        pointer = json.loads(latest)
        check(pointer['release_seq'] == 2, 'Wrong latest release')
        for name, expected_count in [('proposals-only', 0), ('reviewed-fixture', 1)]:
            raw, _ = get(f'/catalog/v1/releases/{name}/manifest', tokens[0])
            envelope = json.loads(raw)
            manifest_bytes = base64.b64decode(envelope['manifest'])
            if name == 'reviewed-fixture':
                check(hashlib.sha256(manifest_bytes).hexdigest() == pointer['manifest_sha256'], 'Latest digest mismatch')
            manifest = json.loads(manifest_bytes)
            for file in manifest['files']:
                path = f"/catalog/v1/releases/{name}/files/{file['name']}"
                data, _ = get(path, tokens[0])
                same, _ = get(path, tokens[1])
                check(data == same and len(data) == file['size'] and hashlib.sha256(data).hexdigest() == file['sha256'], 'Artifact mismatch')
                if file['name'] == 'classifications.json':
                    check(len(json.loads(data)) == expected_count, 'Unreviewed proposal leaked')
        ctl('revoke-token', '-id', token_ids[0])
        get(latest_path, tokens[0], headers['ETag'], 401)
        get(latest_path, tokens[1])
        get('/api/projects', tokens[1], expected=404)
        ctl('set-installation', '-id', 'installation-b', '-enabled=false')
        get(latest_path, tokens[1], expected=401)
        logs = (WORK / 'server.log').read_text()
        check(all(token not in logs for token in tokens), 'Token in logs')
        print('PASS: real CLI/server, proposals excluded, reviewed snapshot, two installations, digests, ETag, revoke/disable; Ed25519 verification is covered by Go protocol/HTTP tests.')
        print('Local artifacts and credentials: ' + str(WORK))
    finally:
        if process is not None:
            process.terminate()
            try:
                process.wait(timeout=25)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        if log is not None:
            log.close()
        subprocess.run(COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
