#!/usr/bin/env python3
"""Run the source-reviewed public Maven study against disposable real services."""
from collections import Counter, defaultdict
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
from urllib.parse import unquote
import uuid

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'dependency-track'))
import catalog_pilot
import pilot
import probe


def identity(purl):
    return unquote(purl.split('?')[0])


def package_key(purl):
    return identity(purl).split('@')[0].removeprefix('pkg:maven/').replace('/', ':')


class Study(catalog_pilot.CatalogPilot):
    def __init__(self, verify_package_signals=False, browser=False):
        super().__init__()
        self.verify_package_signals = verify_package_signals
        self.browser = browser

    def snapshot(self):
        result = {'projects': {}, 'dashboard': self.api('GET', '/api/dashboard', role='viewer')}
        all_rows, candidates = [], []
        for name, ids in self.selected.items():
            rows = self.report(ids['project_id'], role='viewer')
            all_rows.extend(rows)
            result['projects'][name] = {'libraries': len(rows), 'classified': sum(bool(r['categories']) for r in rows), 'roles': dict(Counter(r['dependency_role'] for r in rows))}
            for row in rows:
                for category in row['categories']:
                    if category['retire_candidate']:
                        candidates.append({'project': name, 'purl': row['purl'], 'package': package_key(row['purl']), 'category': category['category_name'], 'source_scope': self.scopes[name][identity(row['purl'])], 'accepted_migration': False})
        result.update(memberships=len(all_rows), classified_memberships=sum(bool(r['categories']) for r in all_rows), unique_packages=len({package_key(r['purl']) for r in all_rows}), classified_packages=len({package_key(r['purl']) for r in all_rows if r['categories']}), candidates=candidates)
        return result

    def run(self):
        manifest = json.loads((HERE / 'manifest.json').read_text())
        classifications = json.loads((HERE / 'classifications.json').read_text())
        reviewed = {p['key']: p for p in classifications['packages']}
        assert 30 <= len(reviewed) <= 50 and len(reviewed) == len(classifications['packages'])
        self.inputs, self.scopes = {}, {}
        observed = set()
        for project in manifest['projects']:
            name = project['name']
            path = HERE / 'boms' / (name + '.json')
            assert hashlib.sha256(path.read_bytes()).hexdigest() == project['bom_sha256'], name
            bom = json.loads(path.read_text())
            assert len(bom['components']) == project['components'] and bom['specVersion'] == '1.5'
            self.inputs[name] = bom
            self.scopes[name] = {identity(c['purl']): c.get('scope', 'required') for c in bom['components']}
            observed.update(package_key(c['purl']) for c in bom['components'])
        assert observed == set(reviewed), 'The reviewed study must exactly match the actual fixture package set'
        self.event('immutable-source-boms-and-reviewed-package-set', projects=len(self.inputs), reviewed_packages=len(reviewed))
        runtime = self.prepare()
        categories = [{'key': 'public:study-' + key, 'name': 'Study / ' + label} for key, label in classifications['categories'].items()]
        proposals = [{'package_key': 'maven:' + p['key'], 'category_keys': ['public:study-' + p['category']], 'evidence': [{'url': p['url'], 'summary': p['summary']}]} for p in classifications['packages']]
        self.setup_catalog({'categories': categories, 'proposals': proposals}, reviewer=classifications['review']['by'], review_reason=classifications['review']['purpose'])
        token, _ = probe.request('POST', '/api/v1/user/login', {'username': 'admin', 'password': 'Shelfmark-local-contract-5.2.2!'}, form=True)
        self.selected, timings = {}, {}
        for project in manifest['projects']:
            name = project['name']
            dt, _ = probe.request('PUT', '/api/v1/project', {'name': 'Public source study / ' + name, 'version': project['tag']}, token=token)
            self.upload(dt['uuid'], self.inputs[name], token)
            local = self.api('POST', pilot.INTEGRATION + '/projects', {'uuid': dt['uuid']}, expected=201)['project_id']
            self.selected[name] = {'external_id': dt['uuid'], 'project_id': local}
            started = time.monotonic()
            self.sync(dt['uuid'], local)
            timings[name] = round(time.monotonic() - started, 3)
            assert len(self.report(local)) == project['components']
            print('Imported real BOM: ' + name, flush=True)
        stages = {'before_catalog': self.snapshot()}
        assert stages['before_catalog']['classified_memberships'] == 0
        self.event('real-dt-imports-without-invented-membership', memberships=stages['before_catalog']['memberships'])
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=204)
        assert self.snapshot() == stages['before_catalog']
        self.activate('pilot-1')
        stages['classified'] = self.snapshot()
        classified = stages['classified']
        assert classified['classified_packages'] == len(reviewed)
        assert classified['classified_memberships'] == classified['memberships']
        assert classified['candidates'] == []
        self.event('source-reviewed-signed-catalog-classifies-observed-packages', packages=classified['classified_packages'], memberships=classified['memberships'])
        if self.verify_package_signals:
            dashboard = classified['dashboard']
            assert len(dashboard['hotspots']) == 1 and dashboard['hotspots'][0]['category_name'] == 'Study / HTTP client'
            assert dashboard['hotspots'][0]['package_count'] == 3
            assert dashboard['unreviewed_hotspots'] == 1
            expected_drift = {'maven:commons-logging:commons-logging': 3, 'maven:commons-io:commons-io': 2, 'maven:org.apache.commons:commons-lang3': 2}
            assert dashboard['version_drift_packages'] == 3
            assert {d['package_key']: len(d['versions']) for d in dashboard['version_drift']} == expected_drift
            self.event('package-hotspot-and-three-version-drift-groups', hotspots=1, drift_packages=3)
        if self.browser:
            subprocess.run(['npm', 'run', 'build'], cwd=pilot.ROOT / 'web', check=True, stdout=subprocess.DEVNULL)
            browser_env = {**os.environ, 'SOURCE_STUDY_E2E_URL': self.base, 'SOURCE_STUDY_E2E_PASSWORD': self.password, 'SOURCE_STUDY_ARTIFACTS': str(pilot.WORK)}
            subprocess.run(['npx', 'playwright', 'test', '--config', 'playwright.portfolio.config.ts'], cwd=pilot.ROOT / 'web', env=browser_env, check=True)
            self.event('browser-package-hotspot-version-project-links-and-admin-access')
        # Deliberately counterfactual policy: compute flags, do not claim approval to migrate.
        standards = {'http-client': 'org.apache.httpcomponents.client5:httpclient5', 'logging-facade': 'org.slf4j:slf4j-api'}
        excluded_standards = []
        for category, key in standards.items():
            row = next((r for ids in self.selected.values() for r in self.report(ids['project_id']) if package_key(r['purl']) == key and r['dependency_role'] == 'direct'), None)
            if row is None:
                excluded_standards.append({'package': key, 'reason': 'No direct dependency in the observed portfolio; not selected as a study standard'})
                continue
            category_id = next(c['category_id'] for c in row['categories'] if c['category_name'] == 'Study / ' + classifications['categories'][category])
            self.api('POST', '/api/organization/libraries/' + row['id'] + '/categories/' + category_id + '/strategic', {'justification': 'Counterfactual research policy only; upstream usage and compatibility not approved'}, expected=204)
        stages['counterfactual_policy'] = self.snapshot()
        self.event('counterfactual-policy-flags-recorded-for-manual-review', flags=len(stages['counterfactual_policy']['candidates']))
        diagnostics = defaultdict(lambda: defaultdict(set))
        observations = []
        for name, ids in self.selected.items():
            for row in self.report(ids['project_id']):
                key = package_key(row['purl'])
                for c in row['categories']:
                    if row['dependency_role'] == 'direct':
                        diagnostics[c['category_name']][key].add(identity(row['purl']))
                observations.append({'project': name, 'purl': row['purl'], 'package': key, 'role': row['dependency_role'], 'source_scope': self.scopes[name][identity(row['purl'])], 'origin': row['classification_origin'], 'release': row['catalog_release_id']})
        families = {cat: {key: sorted(versions) for key, versions in packages.items()} for cat, packages in diagnostics.items() if sum(len(versions) for versions in packages.values()) >= 2}
        before = self.snapshot()
        for ids in self.selected.values():
            self.sync(ids['external_id'], ids['project_id'])
        assert self.snapshot() == before
        self.event('repeat-imports-preserve-counts-and-policy')
        self.catalog.terminate()
        self.catalog.wait(timeout=25)
        requests_before = len(self.requests)
        self.start()
        assert self.snapshot() == before
        ids = next(iter(self.selected.values()))
        self.sync(ids['external_id'], ids['project_id'])
        assert self.snapshot() == before and len(self.requests) == requests_before
        logs = (pilot.WORK / 'shelfmark.log').read_text() + (pilot.WORK / 'catalog.log').read_text()
        assert all(secret not in logs for secret in [runtime['api_key'], self.password, (pilot.WORK / 'catalog.token').read_text().strip()])
        self.event('public-portfolio-restarts-and-reimports-with-catalog-offline')
        return {'result': 'pass', 'public_source_data': True, 'synthetic_membership': False, 'dt_version': runtime['version'], 'catalog_review': classifications['review'], 'events': self.events, 'initial_sync_seconds': timings, 'source_scopes': dict(Counter(o['source_scope'] for o in observations)), 'stages': stages, 'excluded_standards': excluded_standards, 'direct_category_package_versions': families, 'observations': observations, 'accepted_migrations': 0, 'limitations': ['Source-declared optional dependencies are not proof of deployed usage.', 'Coverage was measured on the same packages selected for manual classification; not held-out classifier accuracy.', 'Category overlap and counterfactual standards do not establish substitutability or savings.', 'Library projects from one upstream family are not a representative enterprise portfolio.']}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--verify-package-signals', action='store_true', help='Assert the package/versions regression on the three real inputs')
    parser.add_argument('--browser', action='store_true', help='Build the SPA and check dashboard/project navigation with Playwright')
    args = parser.parse_args()
    pilot.WORK = Path(tempfile.mkdtemp(prefix='shelfmark-public-source-study-'))
    pilot.COMPOSE = ['docker', 'compose', '-p', 'public-study-' + uuid.uuid4().hex[:8], '-f', str(pilot.ROOT / 'tools/dependency-track/compose.yaml'), '-f', str(pilot.ROOT / 'tools/dependency-track/pilot.compose.yaml')]
    run = Study(verify_package_signals=args.verify_package_signals, browser=args.browser)
    try:
        result = run.run()
        (pilot.WORK / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: public source study; results: ' + str(pilot.WORK / 'results.json'), flush=True)
    finally:
        try:
            run.cleanup()
        finally:
            subprocess.run(pilot.COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
