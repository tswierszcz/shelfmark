#!/usr/bin/env python3
"""Exercise real DT -> organization -> signed catalog with synthetic data only."""
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid

import pilot
import probe


def port():
    with socket.socket() as reserve:
        reserve.bind(('127.0.0.1', 0))
        return reserve.getsockname()[1]


class CatalogPilot(pilot.Pilot):
    def __init__(self):
        super().__init__()
        self.catalog = None
        self.catalog_log = None
        self.recorder = None
        self.recorder_thread = None
        self.requests = []

    def ctl(self, *args):
        return subprocess.check_output([str(pilot.WORK / 'catalogctl'), *args], env=self.catalog_env, text=True)

    def setup_catalog(self, seed=None, reviewer='synthetic-reviewer', review_reason='Synthetic pilot only'):
        self.sql('CREATE DATABASE public_catalog')
        self.catalog_env = {**self.env, 'CATALOG_DATABASE_URL': self.env['DATABASE_URL'].replace('/shelfmark?', '/public_catalog?'), 'CATALOG_ADDR': '127.0.0.1:' + str(port())}
        for binary in ['catalogctl', 'catalog-server']:
            subprocess.run(['go', 'build', '-o', str(pilot.WORK / binary), './cmd/' + binary], cwd=pilot.ROOT / 'backend', check=True)
        self.ctl('keygen', '-private-file', str(pilot.WORK / 'private.pem'), '-public-file', str(pilot.WORK / 'public.pem'))
        self.at = datetime.now(timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ')
        if seed is None:
            packages = ['maven:org.apache.commons:commons-lang3', 'maven:com.google.guava:guava', 'maven:example:cache-only']
            seed = {'categories': [{'key': 'public:synthetic-utility', 'name': 'Synthetic catalog utility'}], 'proposals': [{'package_key': key, 'category_keys': ['public:synthetic-utility'], 'evidence': [{'url': 'https://example.test/synthetic', 'summary': 'Synthetic pilot classification; no claim of product accuracy'}]} for key in packages]}
        packages = [proposal['package_key'] for proposal in seed['proposals']]
        (pilot.WORK / 'seed.json').write_text(json.dumps(seed))
        self.ctl('import', '-file', str(pilot.WORK / 'seed.json'), '-by', reviewer)
        for key in packages:
            self.ctl('review', '-package', key, '-generation', '1', '-by', reviewer, '-reason', review_reason, '-at', self.at)
        self.publish('pilot-1')
        self.catalog_log = (pilot.WORK / 'catalog.log').open('ab')
        self.catalog = subprocess.Popen([str(pilot.WORK / 'catalog-server')], env=self.catalog_env, stdout=self.catalog_log, stderr=subprocess.STDOUT)
        upstream = 'http://' + self.catalog_env['CATALOG_ADDR']
        def ready():
            try:
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(upstream + '/healthz', timeout=2) as response:
                    return response.status == 200
            except urllib.error.URLError:
                return False
        pilot.wait_for(ready, 'catalog startup')
        # Record the actual HTTP request envelope without retaining credentials.
        records = self.requests
        class Recorder(BaseHTTPRequestHandler):
            def do_GET(handler):
                body = handler.rfile.read(int(handler.headers.get('Content-Length', '0')))
                records.append({'method': handler.command, 'path': handler.path, 'body_bytes': len(body), 'headers': {k.lower(): v for k, v in handler.headers.items() if k.lower() != 'authorization'}})
                request = urllib.request.Request(upstream + handler.path, headers={'Authorization': handler.headers.get('Authorization', '')})
                try:
                    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(request, timeout=5) as response:
                        payload = response.read()
                        handler.send_response(response.status)
                        handler.send_header('Content-Length', str(len(payload)))
                        handler.end_headers()
                        handler.wfile.write(payload)
                except urllib.error.HTTPError as error:
                    handler.send_error(error.code)
                except urllib.error.URLError:
                    handler.send_error(502)

            def log_message(handler, *args):
                pass
        self.recorder = ThreadingHTTPServer(('127.0.0.1', 0), Recorder)
        self.recorder_thread = threading.Thread(target=self.recorder.serve_forever, daemon=True)
        self.recorder_thread.start()
        self.ctl('issue-token', '-installation', 'synthetic-dt-catalog-pilot', '-expires', (datetime.now(timezone.utc) + timedelta(hours=1)).strftime('%Y-%m-%dT%H:%M:%SZ'), '-token-file', str(pilot.WORK / 'catalog.token'))
        (pilot.WORK / 'trusted.json').write_text(json.dumps({'pilot-key': str(pilot.WORK / 'public.pem')}))
        self.env.update(PUBLIC_CATALOG_URL='http://127.0.0.1:' + str(self.recorder.server_port), PUBLIC_CATALOG_SOURCE_ID='synthetic-pilot', PUBLIC_CATALOG_TOKEN_FILE=str(pilot.WORK / 'catalog.token'), PUBLIC_CATALOG_TRUSTED_KEYS_FILE=str(pilot.WORK / 'trusted.json'), PUBLIC_CATALOG_ALLOW_HTTP='true')
        self.start()

    def publish(self, release):
        self.ctl('publish', '-release-id', release, '-key-id', 'pilot-key', '-key-file', str(pilot.WORK / 'private.pem'), '-at', self.at)

    def activate(self, release):
        preview = self.api('GET', '/api/public-catalog/releases/' + release + '/preview')
        self.api('POST', '/api/public-catalog/activate', {'release_id': release, 'expected_active_release_id': preview['active_release_id'] or '', 'preview_digest': preview['digest'], 'reason': 'Synthetic joint pilot', 'rollback': preview['rollback']}, role='admin', expected=204)

    def run(self):
        manifest = self.prepare()
        self.setup_catalog()
        fixture = next(p for p in manifest['projects'] if p['name'] == 'full-graph')
        external_id = fixture['uuid']
        project_id = self.api('POST', pilot.INTEGRATION + '/projects', {'uuid': external_id}, expected=201)['project_id']
        self.sync(external_id, project_id)
        baseline = self.report(project_id)
        assert len(baseline) == 3 and all(not row['categories'] for row in baseline)
        runs = self.history(project_id)
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=204)
        assert self.report(project_id) == baseline
        self.event('dt-import-and-staging-without-classification', libraries=3, classified=0)
        started = time.monotonic()
        self.activate('pilot-1')
        report = self.report(project_id)
        public = [r for r in report if r['classification_origin'] == 'public']
        assert len(public) == 2 and all(r['catalog_release_id'] == 'pilot-1' for r in public)
        assert len(report) == 3 and self.history(project_id) == runs
        assert int(self.sql('SELECT count(*) FROM libraries')) == 3
        self.event('catalog-activation-independent-of-dt-import', started, libraries=3, classified=2, coverage=2/3)
        lang = next(r for r in report if r['purl'].startswith('pkg:maven/org.apache.commons/commons-lang3@'))
        category_id = lang['categories'][0]['category_id']
        self.api('PUT', '/api/catalog/libraries/' + lang['id'] + '/classification', {'scope': 'library', 'category_ids': [category_id], 'reason': 'Synthetic organization decision'}, role='admin', expected=204)
        self.api('POST', '/api/organization/libraries/' + lang['id'] + '/categories/' + category_id + '/strategic', {'justification': 'Synthetic local standard'}, expected=204)
        assert self.history(project_id) == runs
        self.ctl('withdraw', '-package', 'maven:org.apache.commons:commons-lang3', '-by', 'synthetic-reviewer', '-reason', 'Synthetic withdrawal', '-at', self.at)
        self.ctl('withdraw', '-package', 'maven:com.google.guava:guava', '-by', 'synthetic-reviewer', '-reason', 'Synthetic withdrawal', '-at', self.at)
        self.publish('pilot-2')
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=204)
        self.activate('pilot-2')
        report = self.report(project_id)
        local = next(r for r in report if r['id'] == lang['id'])
        assert local['classification_origin'] == 'local' and local['categories']
        assert any(c['category_id'] == category_id and c['strategic'] for c in local['categories'])
        assert sum(bool(r['categories']) for r in report) == 1
        assert self.history(project_id) == runs
        self.event('local-correction-survives-public-withdrawal', classified=1, libraries=3)
        self.activate('pilot-1')
        self.catalog.terminate()
        self.catalog.wait(timeout=25)
        before = self.report(project_id, role='viewer')
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=502)
        assert self.report(project_id, role='viewer') == before
        self.start()
        assert self.report(project_id, role='viewer') == before
        self.event('offline-catalog-restart-retains-report-and-local-decision')
        token, _ = probe.request('POST', '/api/v1/user/login', {'username': 'admin', 'password': 'Shelfmark-local-contract-5.2.2!'}, form=True)
        changed = json.loads((probe.FIXTURES / 'full-graph.input.json').read_text())
        new = probe.component('com.google.guava', 'guava', '33.4.0-jre')
        internal = probe.component('example.internal', 'private-fixture', '1')
        changed['components'] = [changed['components'][0], new, internal]
        changed['dependencies'] = [{'ref': 'synthetic-root', 'dependsOn': [c['bom-ref'] for c in changed['components']]}] + [{'ref': c['bom-ref'], 'dependsOn': []} for c in changed['components']]
        self.upload(external_id, changed, token)
        traffic_before = len(self.requests)
        started = time.monotonic()
        self.sync(external_id, project_id)
        report = self.report(project_id)
        guava = next(r for r in report if r['purl'] == new['purl'])
        private = next(r for r in report if r['purl'] == internal['purl'])
        assert guava['classification_origin'] == 'public' and guava['catalog_release_id'] == 'pilot-1'
        assert not private['categories']
        local = next(r for r in report if r['id'] == lang['id'])
        assert local['classification_origin'] == 'local' and any(c['strategic'] for c in local['categories'])
        assert len(self.requests) == traffic_before
        self.event('dt-update-offline-inherits-cache-and-retains-internal-unknown', started, libraries=3, classified=2, central_requests_during_import=0)
        allowed = {'/catalog/v1/channels/maven-reviewed/latest'}
        for release in ['pilot-1', 'pilot-2']:
            allowed.update('/catalog/v1/releases/' + release + '/' + name for name in ['manifest', 'files/taxonomy.json', 'files/classifications.json'])
        assert self.requests and all(r['method'] == 'GET' and r['path'] in allowed and r['body_bytes'] == 0 for r in self.requests)
        expected_headers = {'host': '127.0.0.1:' + str(self.recorder.server_port), 'user-agent': 'Go-http-client/1.1', 'accept': 'application/json', 'accept-encoding': 'gzip', 'connection': 'close'}
        assert all(all(k in expected_headers and v == expected_headers[k] for k, v in r['headers'].items()) for r in self.requests)
        logs = (pilot.WORK / 'shelfmark.log').read_text() + (pilot.WORK / 'catalog.log').read_text()
        assert all(secret not in logs for secret in [manifest['api_key'], self.password, (pilot.WORK / 'catalog.token').read_text().strip()])
        self.event('recorded-central-traffic-contains-only-release-paths', requests=len(self.requests))
        return {'result': 'pass', 'synthetic_only': True, 'dt_version': manifest['version'], 'classification_mode': 'organization', 'events': self.events, 'central_requests': self.requests}

    def cleanup(self):
        self.stop()
        if self.catalog is not None and self.catalog.poll() is None:
            self.catalog.terminate()
            self.catalog.wait(timeout=25)
        if self.catalog_log:
            self.catalog_log.close()
        if self.recorder:
            self.recorder.shutdown()
            self.recorder.server_close()
            self.recorder_thread.join(timeout=5)


def main():
    pilot.WORK = Path(tempfile.mkdtemp(prefix='shelfmark-catalog-dt-pilot-'))
    pilot.COMPOSE = ['docker', 'compose', '-p', 'catalog-dt-' + uuid.uuid4().hex[:8], '-f', str(pilot.ROOT / 'tools/dependency-track/compose.yaml'), '-f', str(pilot.ROOT / 'tools/dependency-track/pilot.compose.yaml')]
    run = CatalogPilot()
    try:
        result = run.run()
        (pilot.WORK / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: joint catalog/DT pilot; artifacts: ' + str(pilot.WORK), flush=True)
    finally:
        try:
            run.cleanup()
        finally:
            subprocess.run(pilot.COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
