#!/usr/bin/env python3
"""Generate real, non-test Maven SBOMs from immutable upstream source commits."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import urllib.request

HERE = Path(__file__).resolve().parent
PLUGIN = 'org.cyclonedx:cyclonedx-maven-plugin:2.9.1:makeBom'


def main(here=HERE):
    work = Path(tempfile.mkdtemp(prefix='shelfmark-open-source-collect-'))
    output = here / 'boms'
    output.mkdir(exist_ok=True)
    settings = work / 'settings.xml'
    settings.write_text('<settings xmlns="http://maven.apache.org/SETTINGS/1.2.0"/>\n')
    env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'JAVA_HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
    manifest = {'plugin': PLUGIN, 'scope': {'test': False, 'provided': False, 'system': False, 'compile': True, 'runtime': True, 'optional': 'Maven optional declarations retained; not proof of deployed usage'}, 'projects': []}
    for project in json.loads((here / 'projects.json').read_text()):
        name, revision = project['name'], project['revision']
        url = 'https://codeload.github.com/' + project['repository'] + '/tar.gz/' + revision
        archive = work / (name + '.tar.gz')
        with urllib.request.urlopen(url, timeout=90) as response:
            archive.write_bytes(response.read())
        destination = work / name
        destination.mkdir()
        with tarfile.open(archive) as source:
            source.extractall(destination, filter='data')
        root, = destination.iterdir()
        generated = work / (name + '-bom')
        cmd = ['mvn', '-B', '-N', '-s', str(settings), '-Dmaven.repo.local=/tmp/shelfmark-open-source-m2', '-f', str(root / project['pom']), PLUGIN, '-DschemaVersion=1.5', '-DincludeTestScope=false', '-DincludeProvidedScope=false', '-DincludeSystemScope=false', '-DincludeCompileScope=true', '-DincludeRuntimeScope=true', '-DdetectUnusedForOptionalScope=false', '-DoutputFormat=json', '-DoutputDirectory=' + str(generated), '-Dcyclonedx.skipAttach=true']
        if project.get('profiles'):
            cmd.append('-P' + ','.join(project['profiles']))
        if project.get('output_timestamp'):
            cmd.append('-Dproject.build.outputTimestamp=' + project['output_timestamp'])
        if project.get('include_not_deployed'):
            cmd.append('-Dcyclonedx.skipNotDeployed=false')
        with (work / (name + '.log')).open('wb') as log:
            subprocess.run(cmd, env=env, stdout=log, stderr=subprocess.STDOUT, check=True, timeout=600)
        bom_path = output / (name + '.json')
        original, = generated.glob('*.json')
        bom_path.write_bytes(original.read_bytes())
        bom = json.loads(bom_path.read_text())
        assert bom['specVersion'] == '1.5' and bom.get('dependencies')
        manifest['projects'].append({**project, 'source_url': url, 'source_sha256': hashlib.sha256(archive.read_bytes()).hexdigest(), 'bom_sha256': hashlib.sha256(bom_path.read_bytes()).hexdigest(), 'components': len(bom.get('components', [])), 'root_purl': bom['metadata']['component']['purl']})
        print(name + ': ' + str(len(bom.get('components', []))) + ' components', flush=True)
        (here / 'manifest.json').write_text(json.dumps(manifest, indent=2) + '\n')
    print('PASS: collected source-derived BOMs; logs: ' + str(work), flush=True)


if __name__ == '__main__':
    main()
