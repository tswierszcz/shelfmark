#!/usr/bin/env python3
"""Start pinned real applications and observe cache behavior in disposable local services."""
import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import time
import urllib.request
from urllib.parse import parse_qs, urlsplit
import uuid

HERE = Path(__file__).resolve().parent
IMAGE = 'maven:3.9.9-eclipse-temurin-17'
REPO = Path('/tmp/shelfmark-open-source-m2')


def command(args, **kwargs):
    return subprocess.check_output(args, text=True, **kwargs).strip()


def source_hashes(root):
    files = [root / 'pom.xml', *sorted((root / 'src/main').rglob('*'))]
    return {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest() for p in files if p.is_file()}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archives', type=Path, help='Reuse downloaded archives only after manifest digest verification')
    args = parser.parse_args()
    work = Path(tempfile.mkdtemp(prefix='shelfmark-cache-runtime-'))
    env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
    prefix = 'cache-study-' + uuid.uuid4().hex[:10]
    names = []
    print('Artifacts: ' + str(work), flush=True)
    manifest = json.loads((HERE / 'manifest.json').read_text())
    (work / 'settings.xml').write_text('<settings xmlns="http://maven.apache.org/SETTINGS/1.2.0"/>\n')
    subprocess.run(['docker', 'pull', IMAGE], check=True, env=env, stdout=subprocess.DEVNULL)
    image = json.loads(command(['docker', 'image', 'inspect', IMAGE], env=env))[0]
    pinned_image = image['RepoDigests'][0]

    def container(name, root):
        names.append(name)
        return ['docker', 'run', '--rm', '--name', name, '--network', 'host', '--user', f'{os.getuid()}:{os.getgid()}',
                '-e', 'MAVEN_CONFIG=' + str(work / 'maven-home'), '-e', 'HOME=' + str(work),
                '-v', f'{work}:{work}', '-v', f'{REPO}:{REPO}', '-w', str(root), pinned_image]

    result = {'date': datetime.now(timezone.utc).isoformat(), 'toolchain_image': pinned_image,
              'launcher_sha256': hashlib.sha256((HERE / 'CacheRuntimeProbe.java').read_bytes()).hexdigest(),
              'runtime_dependencies': {}, 'projects': {}, 'scenarios': {},
              'instrumentation': ['Full SpringApplication context with embedded HTTP server on loopback/random port.',
                                  'External launcher, no replaced application beans or edited upstream sources.',
                                  'Hibernate statistics enabled; devtools restart and Docker Compose discovery disabled.',
                                  'Browser asset build omitted; Java backend/resource/compiler goals only.'],
              'accepted_migrations': 0}
    try:
        roots = {}
        for project in manifest['projects']:
            name = project['name']
            if name not in ['petclinic', 'jhipster']:
                continue
            archive = work / (name + '.tar.gz')
            if args.archives:
                archive.write_bytes((args.archives / archive.name).read_bytes())
            else:
                with urllib.request.urlopen(project['source_url'], timeout=90) as response:
                    archive.write_bytes(response.read())
            assert hashlib.sha256(archive.read_bytes()).hexdigest() == project['source_sha256'], name
            destination = work / name
            destination.mkdir()
            with tarfile.open(archive) as source:
                source.extractall(destination, filter='data')
            root, = destination.iterdir()
            roots[name] = root
            before = source_hashes(root)
            cp = work / (name + '.classpath')
            build = ['mvn', '-B', '-s', str(work / 'settings.xml'), '-Dmaven.repo.local=' + str(REPO),
                     'org.apache.maven.plugins:maven-resources-plugin:3.3.1:resources',
                     'org.apache.maven.plugins:maven-compiler-plugin:3.14.1:compile',
                     'org.apache.maven.plugins:maven-dependency-plugin:3.9.0:build-classpath',
                     'org.apache.maven.plugins:maven-dependency-plugin:3.9.0:tree',
                     '-DincludeScope=runtime', '-Dmdep.outputFile=' + str(cp),
                     '-Dincludes=org.glassfish.jaxb:*,com.sun.istack:*',
                     '-DoutputFile=' + str(work / (name + '.jaxb-tree.txt'))]
            if project['profiles']:
                build.append('-P' + ','.join(project['profiles']))
            with (work / (name + '.build.log')).open('wb') as log:
                subprocess.run(container(prefix + '-build-' + name, root) + build, env=env, check=True, stdout=log, stderr=subprocess.STDOUT, timeout=600)
            assert before == source_hashes(root), 'Build changed upstream sources'
            deps = cp.read_text().strip().split(':')
            assert all('/junit/' not in p and '/org/testcontainers/' not in p and '/spring-boot-test/' not in p for p in deps), 'Test dependencies leaked into runtime'
            expected = set()
            bom = json.loads((HERE / 'boms' / (name + '.json')).read_text())
            for component in bom['components']:
                qualifiers = parse_qs(urlsplit(component['purl']).query)
                classifier = qualifiers.get('classifier', [''])[0]
                filename = component['name'] + '-' + component['version'] + ('-' + classifier if classifier else '') + '.jar'
                expected.add(component['group'].replace('.', '/') + '/' + component['name'] + '/' + component['version'] + '/' + filename)
            actual = {str(Path(p).relative_to(REPO)) for p in deps}
            assert not actual - expected, {'project': name, 'outside_original_bom': sorted(actual - expected)}
            result['runtime_dependencies'][name] = [{'artifact': str(Path(p).relative_to(REPO)), 'sha256': hashlib.sha256(Path(p).read_bytes()).hexdigest()} for p in deps]
            probe = work / (name + '-probe')
            probe.mkdir()
            (probe / 'CacheRuntimeProbe.java').write_bytes((HERE / 'CacheRuntimeProbe.java').read_bytes())
            with (work / (name + '.probe-build.log')).open('wb') as log:
                subprocess.run(container(prefix + '-javac-' + name, root) + ['javac', '-proc:none', '-cp', cp.read_text().strip(), '-d', str(probe), str(probe / 'CacheRuntimeProbe.java')], env=env, check=True, stdout=log, stderr=subprocess.STDOUT, timeout=60)
            result['projects'][name] = {'revision': project['revision'], 'source_sha256': project['source_sha256'],
                                        'source_files_unchanged': True, 'profiles': project['profiles'],
                                        'classpath_matches_original_bom': actual == expected, 'runtime_artifacts': len(deps),
                                        'bom_only_artifacts': sorted(expected - actual),
                                        'jaxb_dependency_tree': (work / (name + '.jaxb-tree.txt')).read_text(),
                                        'build_command': build, 'source_files': before}
            print('Compiled unchanged backend: ' + name, flush=True)
        dbname = prefix + '-postgres'
        names.append(dbname)
        subprocess.run(['docker', 'run', '--rm', '-d', '--name', dbname, '-e', 'POSTGRES_DB=cache_study',
                        '-e', 'POSTGRES_USER=cache_study', '-e', 'POSTGRES_PASSWORD=local-study-only', 'postgres:16-alpine'], env=env, check=True, stdout=subprocess.DEVNULL)
        deadline = time.monotonic() + 60
        while subprocess.run(['docker', 'exec', dbname, 'pg_isready', '-U', 'cache_study'], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode:
            assert time.monotonic() < deadline, 'Postgres startup timeout'
            time.sleep(0.5)
        ip = command(['docker', 'inspect', '-f', '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}', dbname], env=env)
        result['postgres_version'] = command(['docker', 'exec', dbname, 'psql', '-U', 'cache_study', '-At', '-c', 'show server_version'], env=env)
        for scenario, name in [('petclinic-default', 'petclinic'), ('jhipster-prod', 'jhipster'), ('jhipster-short-ttl', 'jhipster'), ('jhipster-small-capacity', 'jhipster')]:
            ttl = scenario.endswith('short-ttl')
            capacity = scenario.endswith('small-capacity')
            root = roots[name]
            cp = str(work / (name + '-probe')) + ':' + str(root / 'target/classes') + ':' + (work / (name + '.classpath')).read_text().strip()
            out = work / (scenario + '.json')
            options = ['--server.address=127.0.0.1', '--server.port=0', '--spring.devtools.restart.enabled=false',
                       '--spring.docker.compose.enabled=false', '--spring.jpa.properties.hibernate.generate_statistics=true',
                       '--management.endpoints.web.exposure.include=health', '--logging.level.org.hibernate.stat=OFF',
                       '--logging.level.org.hibernate.engine.internal.StatisticalLoggingSessionEventListener=OFF']
            if name == 'jhipster':
                options += ['--spring.profiles.active=prod', '--spring.datasource.url=jdbc:postgresql://' + ip + ':5432/cache_study',
                            '--spring.datasource.username=cache_study', '--spring.datasource.password=local-study-only']
            if ttl:
                options += ['--jhipster.cache.ehcache.time-to-live-seconds=1', '--jhipster.cache.ehcache.max-entries=10']
            if capacity:
                options += ['--jhipster.cache.ehcache.max-entries=10']
            started = time.monotonic()
            with (work / (scenario + '.log')).open('wb') as log:
                subprocess.run(container(prefix + '-' + scenario, root) + ['java', '-Dspring.devtools.restart.enabled=false', '-cp', cp, 'CacheRuntimeProbe', name, str(out), 'ttl' if ttl else 'capacity' if capacity else 'baseline', *options], env=env, check=True, stdout=log, stderr=subprocess.STDOUT, timeout=180)
            result['scenarios'][scenario] = {'result': 'pass', 'seconds': round(time.monotonic() - started, 3), 'controlled_ttl_override': ttl, 'controlled_capacity_override': ttl or capacity, **json.loads(out.read_text())}
            print('PASS: ' + scenario, flush=True)
        for name, root in roots.items():
            assert source_hashes(root) == result['projects'][name]['source_files'], 'Runtime changed upstream source files'
        result['result'] = 'pass'
        (work / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: cache runtime study; results: ' + str(work / 'results.json'), flush=True)
    finally:
        for name in reversed(names):
            subprocess.run(['docker', 'rm', '-f', name], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        assert not command(['docker', 'ps', '-aq', '--filter', 'name=' + prefix], env=env), 'Study containers remain after cleanup'


if __name__ == '__main__':
    main()
