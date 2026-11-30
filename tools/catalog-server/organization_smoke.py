#!/usr/bin/env python3
"""Provision a real catalog and two isolated organizations, including browser E2E."""
from datetime import datetime, timedelta, timezone
import http.cookiejar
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
WORK = Path(tempfile.mkdtemp(prefix='shelfmark-catalog-organizations-'))
COMPOSE = ['docker', 'compose', '-p', 'catalog-organizations-' + uuid.uuid4().hex[:8], '-f', str(ROOT / 'tools/catalog-server/compose.yaml')]


def port():
    with socket.socket() as reserve:
        reserve.bind(('127.0.0.1', 0))
        return reserve.getsockname()[1]


def main():
    processes = []
    logs = []
    events = []
    def event(name):
        events.append({'scenario': name, 'result': 'pass'})
        print('PASS: ' + name, flush=True)
    def sql(db, query):
        return subprocess.check_output(COMPOSE + ['exec', '-T', 'db', 'psql', '-U', 'catalog', '-d', db, '-At', '-v', 'ON_ERROR_STOP=1', '-c', query], text=True).strip()
    def start(binary, env, name):
        log = (WORK / (name + '.log')).open('ab')
        logs.append(log)
        process = subprocess.Popen([str(WORK / binary)], env=env, cwd=ROOT / 'backend', stdout=log, stderr=subprocess.STDOUT)
        processes.append(process)
        return process
    def stop(process):
        process.terminate()
        try:
            process.wait(timeout=25)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
    def wait_ready(base):
        deadline = time.monotonic() + 20
        while True:
            try:
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(base + '/healthz', timeout=2) as response:
                    if response.status == 200:
                        return
            except urllib.error.URLError:
                pass
            if time.monotonic() >= deadline:
                raise AssertionError('Local server startup timed out')
            time.sleep(0.1)
    try:
        subprocess.run(COMPOSE + ['up', '-d', '--wait'], check=True, stdout=subprocess.DEVNULL)
        db_port = subprocess.check_output(COMPOSE + ['port', 'db', '5432'], text=True).strip().rsplit(':', 1)[1]
        base_env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
        catalog_env = {**base_env, 'CATALOG_DATABASE_URL': f'postgres://catalog:local-smoke-only@127.0.0.1:{db_port}/catalog?sslmode=disable', 'CATALOG_ADDR': f'127.0.0.1:{port()}'}
        for binary in ['catalogctl', 'catalog-server', 'shelfmark']:
            subprocess.run(['go', 'build', '-o', str(WORK / binary), './cmd/' + binary], cwd=ROOT / 'backend', check=True)
        def ctl(*args):
            return subprocess.check_output([str(WORK / 'catalogctl'), *args], env=catalog_env, text=True)
        at = datetime.now(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        ctl('keygen', '-private-file', str(WORK / 'private.pem'), '-public-file', str(WORK / 'public.pem'))
        seed = {'categories': [{'key': 'public:utility', 'name': 'utility'}], 'proposals': [{'package_key': 'maven:example:' + name, 'category_keys': ['public:utility'], 'evidence': [{'url': 'https://example.test/fixture', 'summary': 'Synthetic test only'}]} for name in ['fixture', 'cache-only']]}
        (WORK / 'seed.json').write_text(json.dumps(seed))
        ctl('import', '-file', str(WORK / 'seed.json'), '-by', 'synthetic-author')
        for name in ['fixture', 'cache-only']:
            ctl('review', '-package', 'maven:example:' + name, '-generation', '1', '-by', 'synthetic-test-reviewer', '-reason', 'Synthetic fixture', '-at', at)
        def publish(release_id):
            ctl('publish', '-release-id', release_id, '-key-id', 'key', '-key-file', str(WORK / 'private.pem'), '-at', at)
        publish('release-1')
        source = start('catalog-server', catalog_env, 'catalog')
        source_url = 'http://' + catalog_env['CATALOG_ADDR']
        wait_ready(source_url)
        password = uuid.uuid4().hex
        hashed = subprocess.check_output(['go', 'run', './cmd/hashpw'], input=password + '\n', text=True, cwd=ROOT / 'backend').split()[-1]
        (WORK / 'trusted.json').write_text(json.dumps({'key': str(WORK / 'public.pem')}))
        organizations = []
        for name in ['a', 'b']:
            db = 'organization_' + name
            sql('catalog', 'CREATE DATABASE ' + db)
            token_file = WORK / (name + '.token')
            ctl('issue-token', '-installation', 'organization-' + name, '-expires', (datetime.now(timezone.utc) + timedelta(hours=1)).strftime('%Y-%m-%dT%H:%M:%SZ'), '-token-file', str(token_file))
            env = {**base_env, 'DATABASE_URL': f'postgres://catalog:local-smoke-only@127.0.0.1:{db_port}/{db}?sslmode=disable', 'CLASSIFICATION_MODE': 'organization', 'SESSION_SECRET': uuid.uuid4().hex, 'PORT': str(port()), 'PUBLIC_CATALOG_URL': source_url, 'PUBLIC_CATALOG_SOURCE_ID': 'reference', 'PUBLIC_CATALOG_TOKEN_FILE': str(token_file), 'PUBLIC_CATALOG_TRUSTED_KEYS_FILE': str(WORK / 'trusted.json'), 'PUBLIC_CATALOG_ALLOW_HTTP': 'true'}
            for role in ['ADMIN', 'ARCHITECT', 'VIEWER']:
                env[role + '_EMAIL'] = role.lower() + '@cache.example.test'
                env[role + '_PASSWORD_HASH'] = hashed
            org = {'name': name, 'db': db, 'env': env, 'base': 'http://127.0.0.1:' + env['PORT'], 'sessions': {}}
            org['process'] = start('shelfmark', env, db)
            wait_ready(org['base'])
            for role in ['admin', 'architect', 'viewer']:
                org['sessions'][role] = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
            organizations.append(org)
        def api(org, method, path, body=None, role='admin', expected=200, raw=False):
            headers = {}
            if body is not None and not raw:
                body = json.dumps(body).encode()
                headers['Content-Type'] = 'application/json'
            if raw:
                headers['Content-Type'] = 'multipart/form-data; boundary=catalog-test-boundary'
            request = urllib.request.Request(org['base'] + path, data=body, headers=headers, method=method)
            try:
                with org['sessions'][role].open(request, timeout=130) as response:
                    status, data = response.status, response.read()
            except urllib.error.HTTPError as error:
                status, data = error.code, error.read()
            if status != expected:
                raise AssertionError(f'{method} {path}: expected {expected}, received {status}')
            return json.loads(data) if data else None
        def activate(org, release):
            preview = api(org, 'GET', '/api/public-catalog/releases/' + release + '/preview')
            api(org, 'POST', '/api/public-catalog/activate', {'release_id': release, 'expected_active_release_id': preview['active_release_id'] or '', 'preview_digest': preview['digest'], 'reason': 'Synthetic integration test', 'rollback': preview['rollback']}, expected=204)
            return preview
        for org in organizations:
            for role in ['admin', 'architect', 'viewer']:
                api(org, 'POST', '/api/login', {'email': role + '@cache.example.test', 'password': password}, role=role)
            bom = {'bomFormat': 'CycloneDX', 'specVersion': '1.5', 'components': [{'type': 'library', 'name': n, 'purl': f'pkg:maven/example/{n}@1'} for n in ['fixture', 'unknown']]}
            body = ('--catalog-test-boundary\r\nContent-Disposition: form-data; name="project_name"\r\n\r\nsynthetic-' + org['name'] + '\r\n--catalog-test-boundary\r\nContent-Disposition: form-data; name="file"; filename="fixture.json"\r\nContent-Type: application/json\r\n\r\n' + json.dumps(bom) + '\r\n--catalog-test-boundary--\r\n').encode()
            imported = api(org, 'POST', '/api/projects/upload', body, role='architect', raw=True)
            org['project_id'] = imported['project_id']
            org['report_path'] = '/api/projects/' + org['project_id'] + '/report'
            report = api(org, 'GET', org['report_path'], role='viewer')
            assert len(report) == 2 and all(not r['categories'] for r in report)
        a, b = organizations
        subprocess.run(['npm', 'run', 'build'], cwd=ROOT / 'web', check=True, stdout=subprocess.DEVNULL)
        browser_env = {**os.environ, 'PUBLIC_CATALOG_E2E_URL': a['base'], 'PUBLIC_CATALOG_E2E_PASSWORD': password, 'PUBLIC_CATALOG_E2E_PROJECT': a['project_id']}
        subprocess.run(['npx', 'playwright', 'test', '--config', 'playwright.catalog.config.ts'], cwd=ROOT / 'web', env=browser_env, check=True)
        event('browser-download-preview-activate-and-report-provenance')
        api(b, 'POST', '/api/public-catalog/fetch', {}, expected=204)
        report = api(b, 'GET', b['report_path'], role='viewer')
        assert all(not r['categories'] for r in report)
        activate(b, 'release-1')
        event('second-organization-staging-is-not-activation')
        for org in organizations:
            report = api(org, 'GET', org['report_path'], role='architect')
            fixture = next(r for r in report if r['purl'] == 'pkg:maven/example/fixture@1')
            assert len(fixture['categories']) == 1 and fixture['catalog_release_id'] == 'release-1'
            org['library_id'] = fixture['id']
            org['category_id'] = fixture['categories'][0]['category_id']
            assert int(sql(org['db'], 'SELECT count(*) FROM libraries')) == 2
        api(a, 'PUT', '/api/catalog/libraries/' + a['library_id'] + '/classification', {'scope': 'library', 'category_ids': [a['category_id']], 'reason': 'Local decision preserved'}, expected=204)
        api(b, 'POST', f"/api/organization/libraries/{b['library_id']}/categories/{b['category_id']}/strategic", {'justification': 'Synthetic standard'}, role='architect', expected=204)
        ctl('withdraw', '-package', 'maven:example:fixture', '-by', 'synthetic-test-reviewer', '-reason', 'Synthetic withdrawal', '-at', at)
        publish('release-2')
        for org in organizations:
            api(org, 'POST', '/api/public-catalog/fetch', {}, expected=204)
            preview = activate(org, 'release-2')
            assert preview['local_preserved'] == (1 if org is a else 0)
            assert preview['standards_to_review'] == (1 if org is b else 0)
        ar = api(a, 'GET', a['report_path'], role='viewer')
        br = api(b, 'GET', b['report_path'], role='viewer')
        assert next(r for r in ar if r['id'] == a['library_id'])['classification_origin'] == 'local'
        assert all(not r['categories'] for r in br)
        event('independent-local-override-and-public-withdrawal')
        activate(b, 'release-1')
        assert sql(b['db'], 'SELECT bool_and(requires_review) FROM strategic_marks') == 't'
        event('explicit-rollback-retains-standard-review')
        stop(source)
        for org in organizations:
            before = api(org, 'GET', org['report_path'], role='viewer')
            api(org, 'POST', '/api/public-catalog/fetch', {}, expected=502)
            assert api(org, 'GET', org['report_path'], role='viewer') == before
            assert int(sql(org['db'], 'SELECT count(*) FROM libraries')) == 2
        event('central-outage-retains-both-reports-and-inventories')
        stop(b['process'])
        b['process'] = start('shelfmark', b['env'], b['db'])
        wait_ready(b['base'])
        assert len(api(b, 'GET', b['report_path'], role='viewer')) == 2
        event('organization-restarts-offline-with-retained-cache')
        for org in organizations:
            log = (WORK / (org['db'] + '.log')).read_text()
            assert (WORK / (org['name'] + '.token')).read_text().strip() not in log
        (WORK / 'results.json').write_text(json.dumps({'result': 'pass', 'synthetic_only': True, 'organizations': 2, 'events': events}, indent=2) + '\n')
        print('PASS: organization catalog integration. Artifacts: ' + str(WORK), flush=True)
    finally:
        for process in reversed(processes):
            if process.poll() is None:
                stop(process)
        for log in logs:
            log.close()
        subprocess.run(COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
