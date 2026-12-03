#!/usr/bin/env python3
"""Run the full Shelfmark worker/API pilot against disposable DT 5.2.2."""
import base64
import http.cookiejar
import json
import os
from pathlib import Path
import socket
import subprocess
import time
import urllib.error
import urllib.request
import uuid

import probe

ROOT = probe.ROOT
WORK = Path('/tmp/shelfmark-dt-pilot')
COMPOSE = ['docker', 'compose', '-p', 'shelfmark-dt-pilot', '-f', str(ROOT / 'tools/dependency-track/compose.yaml'), '-f', str(ROOT / 'tools/dependency-track/pilot.compose.yaml')]
INTEGRATION = '/api/integrations/dependency-track'


def compose(*args):
    return subprocess.check_output(COMPOSE + list(args), text=True).strip()


def wait_for(check, description, timeout=30):
    deadline = time.monotonic() + timeout
    while True:
        result = check()
        if result:
            return result
        if time.monotonic() >= deadline:
            raise AssertionError('Timed out: ' + description)
        time.sleep(0.5)


class Pilot:
    def __init__(self):
        self.process = None
        self.log = None
        self.events = []
        self.sessions = {}
        self.env = {}
        self.base = ''
        self.password = uuid.uuid4().hex

    def event(self, name, started=None, **metrics):
        result = {'scenario': name, 'result': 'pass', **metrics}
        if started is not None:
            result['seconds'] = round(time.monotonic() - started, 3)
        self.events.append(result)
        print(json.dumps(result), flush=True)

    def api(self, method, path, body=None, role='architect', expected=200):
        headers = {}
        data = None
        if body is not None:
            headers['Content-Type'] = 'application/json'
            data = json.dumps(body).encode()
        request = urllib.request.Request(self.base + path, data=data, headers=headers, method=method)
        try:
            with self.sessions[role].open(request, timeout=10) as response:
                status, raw = response.status, response.read()
        except urllib.error.HTTPError as error:
            status, raw = error.code, error.read()
        if status != expected:
            raise AssertionError(f'{method} {path}: expected HTTP {expected}, received {status}')
        return json.loads(raw) if raw else None

    def stop(self):
        if self.process is not None:
            self.process.terminate()
            try:
                self.process.wait(timeout=30)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()
            self.process = None
        if self.log is not None:
            self.log.close()
            self.log = None

    def start(self, interval=''):
        self.stop()
        self.env['DEPENDENCY_TRACK_SYNC_INTERVAL'] = interval
        self.log = (WORK / 'shelfmark.log').open('ab')
        self.process = subprocess.Popen([str(WORK / 'shelfmark')], env=self.env, cwd=ROOT / 'backend', stdout=self.log, stderr=subprocess.STDOUT)
        def ready():
            if self.process.poll() is not None:
                raise AssertionError('Shelfmark exited during startup; inspect local pilot log')
            try:
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(self.base + '/healthz', timeout=2) as response:
                    return response.status == 200
            except urllib.error.URLError:
                return False
        wait_for(ready, 'Shelfmark startup')
        for role in ['admin', 'architect', 'viewer']:
            self.sessions[role] = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
            self.api('POST', '/api/login', {'email': role + '@pilot.example.test', 'password': self.password}, role=role)

    def sql(self, query):
        return compose('exec', '-T', 'shelfmark-db', 'psql', '-U', 'shelfmark', '-d', 'shelfmark', '-At', '-v', 'ON_ERROR_STOP=1', '-c', query)

    def state(self, external_id):
        return next(p for p in self.api('GET', INTEGRATION)['projects'] if p['uuid'] == external_id)

    def report(self, project_id, role='architect'):
        return self.api('GET', f'/api/projects/{project_id}/report', role=role)

    def history(self, project_id):
        return self.api('GET', f'/api/projects/{project_id}/sync-runs')

    def wait_run(self, project_id, run_id):
        def terminal():
            return next((r for r in self.history(project_id) if r['id'] == run_id and r['status'] not in ['queued', 'running']), None)
        return wait_for(terminal, 'sync run ' + run_id, 150)

    def sync(self, external_id, project_id, expected='succeeded', digest=None):
        body = {'accept_empty_digest': digest} if digest else {}
        run_id = self.api('POST', f'{INTEGRATION}/projects/{external_id}/sync', body, expected=202)['run_id']
        run = self.wait_run(project_id, run_id)
        assert run['status'] == expected, run
        return run

    def upload(self, external_id, bom, token):
        uploaded, _ = probe.request('PUT', '/api/v1/bom', {'project': external_id, 'bom': base64.b64encode(json.dumps(bom).encode()).decode()}, token=token)
        wait_for(lambda: not probe.request('GET', '/api/v1/bom/token/' + uploaded['token'], token=token)[0]['processing'], 'DT BOM processing', 120)

    def prepare(self):
        WORK.mkdir(parents=True, exist_ok=True)
        subprocess.run(COMPOSE + ['up', '-d', '--wait'], check=True, stdout=subprocess.DEVNULL)
        probe.COMPOSE = COMPOSE
        # Pilot output stays in /tmp; captured regression fixtures are unchanged.
        probe.FIXTURES = WORK / 'fixtures'
        probe.RUNTIME = WORK / 'live.json'
        probe.main()
        manifest = json.loads(probe.RUNTIME.read_text())
        db_ip = compose('exec', '-T', 'shelfmark-db', 'hostname', '-i').split()[0]
        subprocess.run(['go', 'build', '-o', str(WORK / 'shelfmark'), './cmd/shelfmark'], cwd=ROOT / 'backend', check=True)
        hash_output = subprocess.check_output(['go', 'run', './cmd/hashpw'], input=self.password + '\n', text=True, cwd=ROOT / 'backend')
        password_hash = hash_output.split()[-1]
        with socket.socket() as reserve:
            reserve.bind(('127.0.0.1', 0))
            port = reserve.getsockname()[1]
        self.base = f'http://127.0.0.1:{port}'
        self.env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
        self.env.update(PORT=str(port), DATABASE_URL=f'postgres://shelfmark:local-pilot-only@{db_ip}:5432/shelfmark?sslmode=disable', SESSION_SECRET=uuid.uuid4().hex, CLASSIFICATION_MODE='organization', OPENROUTER_API_KEY='', DEPENDENCY_TRACK_API_URL=manifest['api_url'], DEPENDENCY_TRACK_API_KEY=manifest['api_key'], DEPENDENCY_TRACK_INSTANCE_ID='synthetic-technical-pilot', DEPENDENCY_TRACK_ALLOW_HTTP='true')
        for role in ['ADMIN', 'ARCHITECT', 'VIEWER']:
            self.env[role + '_EMAIL'] = role.lower() + '@pilot.example.test'
            self.env[role + '_PASSWORD_HASH'] = password_hash
        self.start()
        return manifest

    def run(self):
        manifest = self.prepare()
        token, _ = probe.request('POST', '/api/v1/user/login', {'username': 'admin', 'password': 'Shelfmark-local-contract-5.2.2!'}, form=True)
        selected = {}
        for name in ['full-graph', 'no-graph', 'mixed']:
            fixture = next(p for p in manifest['projects'] if p['name'] == name)
            external_id = fixture['uuid']
            project_id = self.api('POST', INTEGRATION + '/projects', {'uuid': external_id}, expected=201)['project_id']
            selected[name] = (external_id, project_id)
            started = time.monotonic()
            self.sync(external_id, project_id)
            report = self.report(project_id)
            assert len(report) == 3
            assert all(not item['categories'] for item in report)
            unknown = sum(item['dependency_role'] == 'unknown' for item in report)
            assert unknown == (3 if name == 'no-graph' else 0)
            assert self.state(external_id)['skipped_count'] == (1 if name == 'mixed' else 0)
            self.event('initial-' + name, started, libraries=3, unknown=unknown, classified=0, skipped=self.state(external_id)['skipped_count'])
            if name != 'full-graph':
                self.api('PATCH', f'{INTEGRATION}/projects/{external_id}', {'enabled': False}, expected=204)
        external_id, project_id = selected['full-graph']
        uuid.UUID(external_id)  # UUID used below only in fixed local SQL statements.
        report = self.report(project_id)
        library_id = next(item['id'] for item in report if item['purl'] == 'pkg:maven/org.apache.commons/commons-lang3@3.17.0')
        category_id = self.api('GET', '/api/catalog/categories')[0]['id']
        self.api('PUT', f'/api/catalog/libraries/{library_id}/classification', {'scope': 'library', 'category_ids': [category_id], 'reason': 'Synthetic pilot local review'}, role='admin', expected=204)
        self.api('POST', f'/api/organization/libraries/{library_id}/categories/{category_id}/strategic', {'justification': 'Synthetic pilot standard'}, expected=204)
        def decisions_preserved():
            classification = self.api('GET', f'/api/catalog/libraries/{library_id}/classification', role='admin')
            assert classification['origin'] == 'local' and classification['category_ids'] == [category_id]
            item = next(item for item in self.report(project_id) if item['id'] == library_id)
            assert any(c['strategic'] and c['category_id'] == category_id for c in item['categories'])
        changed = json.loads((probe.FIXTURES / 'full-graph.input.json').read_text())
        a = changed['components'][0]
        new = probe.component('org.slf4j', 'slf4j-api', '2.0.16')
        changed['components'] = [a, new]
        changed['dependencies'] = [{'ref': 'synthetic-root', 'dependsOn': [a['bom-ref'], new['bom-ref']]}, {'ref': a['bom-ref'], 'dependsOn': []}, {'ref': new['bom-ref'], 'dependsOn': []}]
        metadata, _ = probe.request('GET', '/api/v1/project/' + external_id, token=token)
        probe.request('POST', '/api/v1/project', {'uuid': external_id, 'name': metadata['name'] + ' updated', 'version': 'pilot-update'}, token=token)
        self.upload(external_id, changed, token)
        started = time.monotonic()
        self.sync(external_id, project_id)
        updated_report = self.report(project_id)
        assert len(updated_report) == 2 and any(item['purl'] == 'pkg:maven/org.slf4j/slf4j-api@2.0.16' for item in updated_report)
        assert self.state(external_id)['version'] == 'pilot-update'
        decisions_preserved()
        self.event('update-preserves-local-decisions', started, libraries=2, classified=1)
        last_success = self.state(external_id)['last_success_at']
        compose('stop', 'api')
        started = time.monotonic()
        failed = self.sync(external_id, project_id, expected='failed')
        assert failed['error_code'] == 'unavailable'
        assert self.report(project_id, role='viewer') == updated_report
        assert self.state(external_id)['last_success_at'] == last_success
        self.event('upstream-outage-retains-report', started, error_code='unavailable')
        started = time.monotonic()
        self.start()
        assert self.report(project_id, role='viewer') == updated_report
        self.event('shelfmark-restarts-while-dt-unavailable', started)
        compose('start', 'api')
        wait_for(lambda: self.dt_ready(), 'DT restart', 60)
        self.sync(external_id, project_id)
        decisions_preserved()
        self.event('retry-after-outage')
        # Simulate the durable state left by a killed process, then run the real recovery loop.
        self.stop()
        self.sql("INSERT INTO project_sync_runs(project_source_id,requested_by,status,lease_token,lease_until) SELECT id,'pilot-restart','running',gen_random_uuid(),now()-interval '1 second' FROM project_sources WHERE external_uuid='" + external_id + "'")
        old_ids = {r['id'] for r in self.history_from_db(project_id)}
        self.start()
        recovered = wait_for(lambda: next((r for r in self.history(project_id) if r['id'] not in old_ids and r['status'] == 'succeeded'), None), 'durable recovery')
        assert recovered['reason'] == 'manual'
        assert any(r['error_code'] == 'lease_expired' for r in self.history(project_id))
        decisions_preserved()
        self.event('expired-lease-recovered-after-restart')
        # One actual wall-clock schedule interval, no direct enqueue or database deadline edits.
        changed['components'].append(probe.component('com.google.guava', 'failureaccess', '1.0.2'))
        changed['dependencies'][0]['dependsOn'].append(changed['components'][-1]['bom-ref'])
        changed['dependencies'].append({'ref': changed['components'][-1]['bom-ref'], 'dependsOn': []})
        self.upload(external_id, changed, token)
        started = time.monotonic()
        self.start(interval='1m')
        scheduled = wait_for(lambda: next((r for r in self.history(project_id) if r['reason'] == 'scheduled' and r['status'] == 'succeeded'), None), 'one real scheduled interval', 90)
        assert len(self.report(project_id)) == 3
        decisions_preserved()
        self.event('real-one-minute-scheduled-sync', started, reason=scheduled['reason'], libraries=3)
        baseline = self.report(project_id)
        self.upload(external_id, json.loads((probe.FIXTURES / 'empty.input.json').read_text()), token)
        # Accelerate the next deadline in this disposable DB; the production worker still claims it.
        self.stop()
        self.sql("UPDATE project_sources SET next_sync_at=now()-interval '1 second' WHERE external_uuid='" + external_id + "'")
        before = {r['id'] for r in self.history_from_db(project_id)}
        self.start(interval='1m')
        empty_run = wait_for(lambda: next((r for r in self.history(project_id) if r['id'] not in before and r['status'] == 'failed'), None), 'scheduled empty refusal')
        assert empty_run['reason'] == 'scheduled' and empty_run['error_code'] == 'empty_confirmation_required'
        assert self.report(project_id) == baseline
        self.event('scheduled-empty-retains-report', accelerated_deadline=True)
        digest = self.state(external_id)['empty_digest']
        self.sync(external_id, project_id, digest=digest)
        assert self.report(project_id) == []
        self.event('manual-empty-confirmation')
        self.api('PATCH', f'{INTEGRATION}/projects/{external_id}', {'enabled': False}, expected=204)
        self.api('POST', f'{INTEGRATION}/projects/{external_id}/sync', {}, expected=409)
        assert self.state(external_id)['enabled'] is False
        self.event('disabled-project-rejects-sync')
        library_count = int(self.sql('SELECT count(*) FROM libraries'))
        assert library_count == 4, library_count
        log = (WORK / 'shelfmark.log').read_text()
        assert manifest['api_key'] not in log and self.password not in log
        self.event('no-duplicate-libraries-or-secret-logs', catalog_libraries=library_count)
        return {'dt_version': '5.2.2', 'classification_mode': 'organization', 'synthetic_only': True, 'result': 'pass', 'events': self.events}

    def history_from_db(self, project_id):
        uuid.UUID(project_id)
        raw = self.sql("SELECT COALESCE(json_agg(r),'[]'::json) FROM (SELECT r.id FROM project_sync_runs r JOIN project_sources ps ON ps.id=r.project_source_id WHERE ps.project_id='" + project_id + "')r")
        return json.loads(raw)

    def dt_ready(self):
        try:
            return probe.request('GET', '/api/version')[0]['version'] == '5.2.2'
        except (RuntimeError, urllib.error.URLError):
            return False


def main():
    pilot = Pilot()
    try:
        result = pilot.run()
        (WORK / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: full worker/API pilot; results in ' + str(WORK / 'results.json'), flush=True)
    finally:
        pilot.stop()
        subprocess.run(COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
