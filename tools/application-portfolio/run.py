#!/usr/bin/env python3
"""Measure three immutable application inventories against disposable real services."""
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import uuid

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'open-source-portfolio'))
from run import catalog_pilot, identity, package_key, pilot, probe


class ApplicationStudy(catalog_pilot.CatalogPilot):
    def snapshot(self):
        result = {'projects': {}, 'dashboard': self.api('GET', '/api/dashboard', role='viewer')}
        all_rows, candidates = [], []
        for name, ids in self.selected.items():
            rows = self.report(ids['project_id'], role='viewer')
            all_rows.extend(rows)
            result['projects'][name] = {
                'libraries': len(rows), 'classified': sum(bool(r['categories']) for r in rows),
                'roles': dict(Counter(r['dependency_role'] for r in rows)),
                'scopes': dict(Counter(r['dependency_scope'] for r in rows)),
            }
            for row in rows:
                for category in row['categories']:
                    if category['retire_candidate']:
                        candidates.append({'project': name, 'purl': row['purl'], 'package': package_key(row['purl']),
                                           'category': category['category_name'], 'source_scope': self.scopes[name][row['purl']],
                                           'dependency_scope': row['dependency_scope'], 'scope_evidence': row['scope_evidence'],
                                           'accepted_migration': False})
        result.update(memberships=len(all_rows), classified_memberships=sum(bool(r['categories']) for r in all_rows),
                      unique_packages=len({package_key(r['purl']) for r in all_rows}),
                      classified_packages=len({package_key(r['purl']) for r in all_rows if r['categories']}), candidates=candidates)
        return result

    def activate(self, release):
        preview = self.api('GET', '/api/public-catalog/releases/' + release + '/preview')
        self.api('POST', '/api/public-catalog/activate', {
            'release_id': release, 'expected_active_release_id': preview['active_release_id'] or '',
            'preview_digest': preview['digest'], 'reason': 'Isolated public application study; no organizational policy',
            'rollback': preview['rollback'],
        }, role='admin', expected=204)

    def run(self):
        manifest = json.loads((HERE / 'manifest.json').read_text())
        catalog = json.loads((HERE / 'classifications.json').read_text())
        reviewed = {p['key'] for p in catalog['packages']}
        assert len(reviewed) == len(catalog['packages'])
        self.inputs, self.scopes, direct = {}, {}, {}
        for project in manifest['projects']:
            name = project['name']
            raw = (HERE / 'boms' / (name + '.json')).read_bytes()
            assert hashlib.sha256(raw).hexdigest() == project['bom_sha256']
            bom = json.loads(raw)
            assert len(bom['components']) == project['components']
            self.inputs[name] = bom
            # Retain qualifiers for membership audits: xmlresolver also has a data classifier.
            self.scopes[name] = {c['purl']: c.get('scope', 'unknown') for c in bom['components']}
            assert len(self.scopes[name]) == len(bom['components'])
            root = bom['metadata']['component']['bom-ref']
            refs = set(next(d['dependsOn'] for d in bom['dependencies'] if d['ref'] == root))
            direct[name] = {c['purl'] for c in bom['components'] if c['bom-ref'] in refs}
            assert all(package_key(p) in reviewed for p in direct[name])
        runtime = self.prepare()
        self.setup_catalog({
            'categories': [{'key': 'public:apps-' + k, 'name': 'Applications / ' + v} for k, v in catalog['categories'].items()],
            'proposals': [{'package_key': 'maven:' + p['key'], 'category_keys': ['public:apps-' + p['category']],
                           'evidence': [{'url': p['url'], 'summary': p['summary']}]} for p in catalog['packages']],
        }, reviewer=catalog['review']['by'], review_reason=catalog['review']['purpose'])
        token, _ = probe.request('POST', '/api/v1/user/login', {'username': 'admin', 'password': 'Shelfmark-local-contract-5.2.2!'}, form=True)
        self.selected, audit, timings = {}, {}, {}
        for project in manifest['projects']:
            name = project['name']
            dt, _ = probe.request('PUT', '/api/v1/project', {'name': 'Public application study / ' + name, 'version': project['tag']}, token=token)
            self.upload(dt['uuid'], self.inputs[name], token)
            exported, _ = probe.request('GET', '/api/v1/bom/cyclonedx/project/' + dt['uuid'] + '?format=json&variant=inventory&version=1.5', token=token)
            scopes = {c['purl']: c.get('scope', 'unknown') for c in exported['components'] if c.get('purl')}
            assert len(scopes) == len(exported['components']) == project['components']
            assert scopes == self.scopes[name], name
            local = self.api('POST', pilot.INTEGRATION + '/projects', {'uuid': dt['uuid']}, expected=201)['project_id']
            self.selected[name] = {'external_id': dt['uuid'], 'project_id': local}
            started = time.monotonic()
            self.sync(dt['uuid'], local)
            timings[name] = round(time.monotonic() - started, 3)
            rows = self.report(local)
            assert len(rows) == project['components']
            assert {r['purl']: r['dependency_scope'] for r in rows} == scopes
            assert all(r['scope_evidence'] == 'explicit' for r in rows)
            assert {r['purl'] for r in rows if r['dependency_role'] == 'direct'} == direct[name]
            audit[name] = {'original': dict(Counter(self.scopes[name].values())), 'dt_export': dict(Counter(scopes.values())), 'api': dict(Counter(r['dependency_scope'] for r in rows)), 'source_direct': len(direct[name])}
            self.event('immutable-bom-dt-api-roundtrip-' + name, components=len(rows), direct=len(direct[name]))
        stages = {'before_catalog': self.snapshot()}
        assert stages['before_catalog']['classified_memberships'] == 0
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=204)
        assert self.snapshot() == stages['before_catalog']
        self.activate('pilot-1')
        stages['classified'] = self.snapshot()
        assert stages['classified']['classified_packages'] == len(reviewed)
        assert stages['classified']['candidates'] == []
        self.event('signed-partial-catalog-with-full-direct-coverage', reviewed_packages=len(reviewed), memberships=stages['classified']['memberships'])
        observations, families = [], defaultdict(lambda: defaultdict(list))
        versions = defaultdict(lambda: defaultdict(set))
        for name, ids in self.selected.items():
            for row in self.report(ids['project_id']):
                key = package_key(row['purl'])
                observations.append({'project': name, 'package': key, 'purl': row['purl'], 'role': row['dependency_role'],
                                     'scope': row['dependency_scope'], 'scope_evidence': row['scope_evidence'],
                                     'categories': [c['category_name'] for c in row['categories']]})
                if row['dependency_role'] == 'direct':
                    versions[key][identity(row['purl']).rsplit('@', 1)[1]].add(name)
                    for c in row['categories']:
                        families[c['category_name']][key].append({'project': name, 'purl': row['purl'], 'scope': row['dependency_scope']})
        groups = {c: dict(packages) for c, packages in families.items() if len(packages) > 1}
        drift = {k: {v: sorted(names) for v, names in vs.items()} for k, vs in versions.items() if len(vs) > 1}
        assert len(groups) == stages['classified']['dashboard']['unreviewed_hotspots'] == 5
        assert len(drift) == stages['classified']['dashboard']['version_drift_packages'] == 6
        # Exercise flag calculation with disposable, explicitly counterfactual policy.
        for category, key in [('local-cache', 'org.ehcache:ehcache'), ('jdbc-driver', 'org.postgresql:postgresql')]:
            row = next(r for ids in self.selected.values() for r in self.report(ids['project_id']) if package_key(r['purl']) == key and r['dependency_role'] == 'direct')
            cid = next(c['category_id'] for c in row['categories'] if c['category_name'] == 'Applications / ' + catalog['categories'][category])
            self.api('POST', '/api/organization/libraries/' + row['id'] + '/categories/' + cid + '/strategic', {'justification': 'Counterfactual research policy only; no approved migration or actual organization'}, expected=204)
        stages['counterfactual_policy'] = self.snapshot()
        assert {(c['project'], c['package']) for c in stages['counterfactual_policy']['candidates']} == {
            ('petclinic', 'com.github.ben-manes.caffeine:caffeine'), ('petclinic', 'com.h2database:h2'),
            ('petclinic', 'com.mysql:mysql-connector-j'),
        }
        before = self.snapshot()
        for ids in self.selected.values():
            self.sync(ids['external_id'], ids['project_id'])
        assert self.snapshot() == before
        self.catalog.terminate()
        self.catalog.wait(timeout=25)
        requests_before = len(self.requests)
        self.start()
        assert self.snapshot() == before
        ids = next(iter(self.selected.values()))
        self.sync(ids['external_id'], ids['project_id'])
        assert self.snapshot() == before and len(self.requests) == requests_before
        self.event('repeat-import-offline-restart-preserves-measurements-and-policy')
        logs = (pilot.WORK / 'shelfmark.log').read_text() + (pilot.WORK / 'catalog.log').read_text()
        assert all(s not in logs for s in [runtime['api_key'], self.password, (pilot.WORK / 'catalog.token').read_text().strip()])
        return {'result': 'pass', 'public_source_data': True, 'synthetic_membership': False, 'dt_version': runtime['version'],
                'catalog_review': catalog['review'], 'events': self.events, 'scope_roundtrip': audit,
                'initial_sync_seconds': timings, 'stages': stages, 'direct_multi_package_categories': groups, 'direct_version_drift': drift,
                'observations': observations, 'accepted_migrations': 0,
                'limitations': ['Prepared partial catalog, not held-out classifier accuracy.',
                               'Declared scope and source references do not establish deployed usage.',
                               'Counterfactual policies are not organizational standards or approved migrations.',
                               'Three public applications, including two Spring samples, are not a representative enterprise portfolio.',
                               'Dashboard hotspot and drift lists are capped; full direct multi-package groups are derived from reports.']}


def main():
    pilot.WORK = Path(tempfile.mkdtemp(prefix='shelfmark-application-study-'))
    pilot.COMPOSE = ['docker', 'compose', '-p', 'app-study-' + uuid.uuid4().hex[:8], '-f', str(pilot.ROOT / 'tools/dependency-track/compose.yaml'), '-f', str(pilot.ROOT / 'tools/dependency-track/pilot.compose.yaml')]
    run = ApplicationStudy()
    try:
        result = run.run()
        (pilot.WORK / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: application study; results: ' + str(pilot.WORK / 'results.json'), flush=True)
    finally:
        try:
            run.cleanup()
        finally:
            subprocess.run(pilot.COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
