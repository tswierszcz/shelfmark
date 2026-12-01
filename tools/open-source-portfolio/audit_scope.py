#!/usr/bin/env python3
"""Observe component scope through the pinned DT version without inventing scope."""
from collections import Counter
import json
from pathlib import Path
import subprocess
import tempfile
import uuid

from run import HERE, identity, pilot, probe


def main():
    pilot.WORK = Path(tempfile.mkdtemp(prefix='shelfmark-scope-audit-'))
    pilot.COMPOSE = ['docker', 'compose', '-p', 'scope-audit-' + uuid.uuid4().hex[:8], '-f', str(pilot.ROOT / 'tools/dependency-track/compose.yaml'), '-f', str(pilot.ROOT / 'tools/dependency-track/pilot.compose.yaml')]
    run = pilot.Pilot()
    try:
        run.prepare()
        token, _ = probe.request('POST', '/api/v1/user/login', {'username': 'admin', 'password': 'Shelfmark-local-contract-5.2.2!'}, form=True)
        result = {'dt_version': '5.2.2', 'projects': {}}
        for project in json.loads((HERE / 'manifest.json').read_text())['projects']:
            name = project['name']
            bom = json.loads((HERE / 'boms' / (name + '.json')).read_text())
            dt, _ = probe.request('PUT', '/api/v1/project', {'name': 'Scope audit / ' + name, 'version': project['tag']}, token=token)
            run.upload(dt['uuid'], bom, token)
            exported, _ = probe.request('GET', '/api/v1/bom/cyclonedx/project/' + dt['uuid'] + '?format=json&variant=inventory&version=1.5', token=token)
            (pilot.WORK / (name + '.export.json')).write_text(json.dumps(exported, indent=2) + '\n')
            scopes = {identity(c['purl']): c.get('scope', 'absent') for c in exported['components'] if c.get('purl')}
            pairs = [{'purl': c['purl'], 'input': c.get('scope', 'absent'), 'export': scopes.get(identity(c['purl']), 'component-absent')} for c in bom['components']]
            result['projects'][name] = {'input_scopes': dict(Counter(p['input'] for p in pairs)), 'export_scopes': dict(Counter(p['export'] for p in pairs)), 'observations': pairs}
            print(name + ': ' + json.dumps({k:v for k,v in result['projects'][name].items() if k != 'observations'}), flush=True)
        (pilot.WORK / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('Scope audit artifacts: ' + str(pilot.WORK), flush=True)
    finally:
        run.stop()
        subprocess.run(pilot.COMPOSE + ['down', '-v'], check=True, stdout=subprocess.DEVNULL)


if __name__ == '__main__':
    main()
