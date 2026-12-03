#!/usr/bin/env python3
"""Simulate a portfolio review using invented libraries and real DT/Shelfmark."""
import copy
import json
from pathlib import Path
import subprocess
import tempfile
import time
import uuid

import catalog_pilot
import pilot
import probe

SCENARIO = Path(__file__).with_name('organization.json')


class OrganizationPilot(catalog_pilot.CatalogPilot):
    def bom(self, project):
        names = list(dict.fromkeys(project['direct'] + project['transitive']))
        components = {name: probe.component(self.scenario['packages'][name]['group'], name, '1.0.0') for name in names}
        root = 'synthetic-organization-' + project['name']
        bom = {'bomFormat': 'CycloneDX', 'specVersion': '1.5', 'metadata': {'component': {'type': 'application', 'name': project['name'], 'version': 'simulation', 'bom-ref': root}}, 'components': list(components.values())}
        if project['graph']:
            # Every transitive component is reachable through the first direct one.
            bom['dependencies'] = [{'ref': root, 'dependsOn': [components[n]['bom-ref'] for n in project['direct']]}]
            for name in names:
                children = project['transitive'] if name == project['direct'][0] else []
                bom['dependencies'].append({'ref': components[name]['bom-ref'], 'dependsOn': [components[n]['bom-ref'] for n in children]})
        return bom

    def snapshot(self):
        reports = {name: self.report(ids['project_id'], role='viewer') for name, ids in self.selected.items()}
        rows = [r for report in reports.values() for r in report]
        candidates = [{'project': name, 'purl': row['purl'], 'category': cat['category_name']} for name, report in reports.items() for row in report for cat in row['categories'] if cat['retire_candidate']]
        return {'dashboard': self.api('GET', '/api/dashboard', role='viewer'), 'memberships': len(rows), 'classified_memberships': sum(bool(r['categories']) for r in rows), 'unknown_roles': sum(r['dependency_role'] == 'unknown' for r in rows), 'candidates': candidates, 'reports': reports}

    def package_row(self, snapshot, name):
        purl = probe.component(self.scenario['packages'][name]['group'], name, '1.0.0')['purl']
        return next(r for report in snapshot['reports'].values() for r in report if r['purl'] == purl)

    def run(self):
        self.scenario = json.loads(SCENARIO.read_text())
        assert self.scenario['synthetic_only'] is True
        self.prepare()
        seed = {'categories': self.scenario['categories'], 'proposals': [{'package_key': 'maven:' + package['group'] + ':' + name, 'category_keys': [package['category']], 'evidence': [{'url': 'https://example.test/simulation', 'summary': 'Invented capability in the synthetic organization scenario'}]} for name, package in self.scenario['packages'].items() if package['category']]}
        self.setup_catalog(seed)
        token, _ = probe.request('POST', '/api/v1/user/login', {'username': 'admin', 'password': 'Shelfmark-local-contract-5.2.2!'}, form=True)
        self.selected = {}
        timings = {}
        for project in self.scenario['projects']:
            dt, _ = probe.request('PUT', '/api/v1/project', {'name': 'Simulation / ' + project['team'] + ' / ' + project['name'], 'version': '1'}, token=token)
            bom = self.bom(project)
            (pilot.WORK / (project['name'] + '.bom.json')).write_text(json.dumps(bom, indent=2) + '\n')
            self.upload(dt['uuid'], bom, token)
            local = self.api('POST', pilot.INTEGRATION + '/projects', {'uuid': dt['uuid']}, expected=201)['project_id']
            self.selected[project['name']] = {'external_id': dt['uuid'], 'project_id': local, 'team': project['team']}
            started = time.monotonic()
            self.sync(dt['uuid'], local)
            timings[project['name']] = round(time.monotonic() - started, 3)
        stages = {'imported': self.snapshot()}
        initial = stages['imported']
        assert initial['dashboard']['projects'] == 6 and initial['memberships'] == 24
        assert initial['classified_memberships'] == 0 and initial['unknown_roles'] == 4
        self.event('six-projects-four-teams-imported', projects=6, teams=4, memberships=24)
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=204)
        self.activate('pilot-1')
        stages['classified'] = self.snapshot()
        classified = stages['classified']
        assert classified['classified_memberships'] == 23 and classified['dashboard']['libraries']['total'] == 7
        assert len(classified['dashboard']['hotspots']) == 2 and classified['dashboard']['unreviewed_hotspots'] == 2
        assert classified['candidates'] == []
        assert not self.package_row(classified, 'ledger-sdk')['categories']
        self.event('signed-cache-reveals-two-unreviewed-capabilities', classified=23, memberships=24, unique_libraries=7, hotspots=2)
        standard = self.package_row(classified, self.scenario['decisions']['http_standard'])
        http_category = standard['categories'][0]['category_id']
        self.api('POST', '/api/organization/libraries/' + standard['id'] + '/categories/' + http_category + '/strategic', {'justification': 'Simulation: architecture group approved the common HTTP client'}, expected=204)
        stages['http_standard'] = self.snapshot()
        reviewed = stages['http_standard']
        assert {c['project'] for c in reviewed['candidates']} == set(self.scenario['decisions']['migrate_projects'])
        assert len(reviewed['candidates']) == 3 and reviewed['dashboard']['unreviewed_hotspots'] == 1
        assert all(not c['retire_candidate'] for r in reviewed['reports']['analytics'] for c in r['categories'])
        assert next(r for r in reviewed['reports']['warehouse'] if r['id'] == standard['id'])['dependency_role'] == 'transitive'
        self.event('architect-standard-identifies-three-project-actions', candidate_projects=3, unknown_graph_excluded=True)
        stream = self.package_row(reviewed, 'json-stream')
        taxonomy = self.api('GET', '/api/catalog/categories')
        stream_name = next(c['name'] for c in self.scenario['categories'] if c['key'] == self.scenario['packages']['json-stream']['review_category'])
        stream_category = next(c['id'] for c in taxonomy if c['name'] == stream_name)
        self.api('PUT', '/api/catalog/libraries/' + stream['id'] + '/classification', {'scope': 'package', 'category_ids': [stream_category], 'reason': 'Simulation: streaming is a distinct requirement, not a JSON object mapping substitute'}, role='admin', expected=204)
        stages['taxonomy_reviewed'] = self.snapshot()
        refined = stages['taxonomy_reviewed']
        assert len(refined['dashboard']['hotspots']) == 1 and refined['dashboard']['unreviewed_hotspots'] == 0
        assert len(refined['candidates']) == 3
        assert self.package_row(refined, 'json-stream')['classification_origin'] == 'local'
        self.publish('portfolio-2')
        self.api('POST', '/api/public-catalog/fetch', {}, role='admin', expected=204)
        self.activate('portfolio-2')
        assert self.package_row(self.snapshot(), 'json-stream')['classification_origin'] == 'local'
        self.event('architecture-review-removes-json-false-positive', remaining_hotspots=1, local_override_survives_release=True)
        # A BOM replacement represents an already completed application migration.
        self.catalog.terminate()
        self.catalog.wait(timeout=25)
        requests_before = len(self.requests)
        for name in self.scenario['decisions']['migrate_projects']:
            project = copy.deepcopy(next(p for p in self.scenario['projects'] if p['name'] == name))
            project['direct'] = list(dict.fromkeys(self.scenario['decisions']['http_standard'] if n == self.scenario['decisions']['http_candidate'] else n for n in project['direct']))
            project['transitive'] = [n for n in project['transitive'] if n not in project['direct']]
            ids = self.selected[name]
            self.upload(ids['external_id'], self.bom(project), token)
            self.sync(ids['external_id'], ids['project_id'])
        stages['after_simulated_migrations'] = self.snapshot()
        final = stages['after_simulated_migrations']
        assert final['candidates'] == [] and final['dashboard']['hotspots'] == []
        assert final['memberships'] == 22 and final['classified_memberships'] == 21 and final['unknown_roles'] == 4
        assert final['dashboard']['libraries']['total'] == 7  # Historic inventory remains.
        assert len(self.requests) == requests_before
        self.start()
        assert self.snapshot() == final
        self.event('three-simulated-migrations-clear-direct-http-hotspot-offline', candidate_projects=0, hotspots=0, historic_libraries=7)
        self.api('POST', '/api/organization/libraries/' + standard['id'] + '/categories/' + http_category + '/strategic', {'justification': 'Viewer must not change policy'}, role='viewer', expected=403)
        self.event('viewer-can-read-but-cannot-choose-standards')
        return {'result': 'pass', 'synthetic_only': True, 'organization': self.scenario['name'], 'teams_are_scenario_metadata': True, 'dt_version': '5.2.2', 'events': self.events, 'initial_sync_seconds': timings, 'stages': stages, 'limitations': ['Invented package capabilities and stipulated HTTP substitutability; no compatibility analysis.', 'No savings, real adoption, classification precision or organization endorsement measured.', 'Unknown graph and private SDK intentionally remain review items.', 'Teams are fixture metadata, not product authorization boundaries.']}


def summarize(result):
    summary = {k: v for k, v in result.items() if k != 'stages'}
    summary['stages'] = {}
    for name, stage in result['stages'].items():
        summary['stages'][name] = {k: v for k, v in stage.items() if k != 'reports'}
        summary['stages'][name]['projects'] = {
            project: {
                'libraries': len(rows),
                'classified': sum(bool(r['categories']) for r in rows),
                'unknown_roles': sum(r['dependency_role'] == 'unknown' for r in rows),
                'candidates': [r['purl'] for r in rows if any(c['retire_candidate'] for c in r['categories'])],
            } for project, rows in stage['reports'].items()
        }
    return summary


def main():
    pilot.WORK = Path(tempfile.mkdtemp(prefix='shelfmark-organization-pilot-'))
    pilot.COMPOSE = ['docker', 'compose', '-p', 'organization-' + uuid.uuid4().hex[:8], '-f', str(pilot.ROOT / 'tools/dependency-track/compose.yaml'), '-f', str(pilot.ROOT / 'tools/dependency-track/pilot.compose.yaml')]
    run = OrganizationPilot()
    try:
        result = run.run()
        (pilot.WORK / 'snapshots.json').write_text(json.dumps(result, indent=2) + '\n')
        (pilot.WORK / 'results.json').write_text(json.dumps(summarize(result), indent=2) + '\n')
        print('PASS: organization simulation; artifacts: ' + str(pilot.WORK), flush=True)
    finally:
        try:
            run.cleanup()
        finally:
            subprocess.run(pilot.COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
