#!/usr/bin/env python3
"""Complete the two upstream external-database test classes for a cache evaluation run."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time
import uuid
import xml.etree.ElementTree as ET

from cache_migration import IMAGE
from cache_runtime import REPO, source_hashes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path, help='Successful cache_evaluation.py artifact directory')
    args = parser.parse_args()
    work = args.work.resolve()
    result = json.loads((work / 'results.json').read_text())
    prefix = 'cache-db-regression-' + uuid.uuid4().hex[:10]
    names = []
    env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
    db_results = {}
    try:
        # Prove the lifecycle fix without changing any upstream test or application bean.
        root, = (work / 'ehcache').iterdir()
        assert source_hashes(root) == result['builds']['ehcache']['sources']
        probe = work / 'ehcache-probe'
        source = Path(__file__).with_name('CacheLifecycleProbe.java')
        (probe / source.name).write_bytes(source.read_bytes())
        cp = str(probe) + ':' + str(root / 'target/classes') + ':' + (work / 'ehcache.classpath').read_text().strip()
        base = ['docker', 'run', '--rm', '--network', 'host', '--cpus=2', '--memory=1g',
                '--user', f'{os.getuid()}:{os.getgid()}', '-v', f'{work}:{work}', '-v', f'{REPO}:{REPO}', '-w', str(root)]
        for suffix, command in [
            ('compile', ['javac', '-proc:none', '-cp', cp, '-d', str(probe), str(probe / source.name)]),
            ('run', ['java', '-Xmx512m', '-XX:ActiveProcessorCount=2', '-Dspring.devtools.restart.enabled=false', '-cp', cp,
                     'CacheLifecycleProbe', str(work / 'lifecycle.json'), '--server.address=127.0.0.1', '--server.port=0',
                     '--spring.docker.compose.enabled=false', '--logging.level.root=WARN'])]:
            name = prefix + '-lifecycle-' + suffix
            names.append(name)
            with (work / ('lifecycle-' + suffix + '.log')).open('wb') as log:
                subprocess.run(base + ['--name', name, IMAGE, *command], check=True, env=env,
                               stdout=log, stderr=subprocess.STDOUT, timeout=180)
        result['lifecycle_regression'] = json.loads((work / 'lifecycle.json').read_text())
        result['lifecycle_probe_sha256'] = hashlib.sha256(source.read_bytes()).hexdigest()
        (work / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: independent contexts, isolated entries, owned managers closed', flush=True)
        for variant in ['caffeine', 'ehcache']:
            root, = (work / variant).iterdir()
            assert source_hashes(root) == result['builds'][variant]['sources'], 'Application sources changed'
            db_results[variant] = {}
            for database, test in [('postgres', 'PostgresIntegrationTests'), ('mysql', 'MySqlIntegrationTests')]:
                properties = ['-Dspring.docker.compose.enabled=false']
                if database == 'postgres':
                    dbname = prefix + '-' + variant + '-postgres-db'
                    names.append(dbname)
                    subprocess.run(['docker', 'run', '-d', '--name', dbname, '-e', 'POSTGRES_USER=petclinic',
                                    '-e', 'POSTGRES_PASSWORD=local-study-only', '-e', 'POSTGRES_DB=petclinic',
                                    '-p', '127.0.0.1::5432', 'postgres:16'], check=True, env=env, stdout=subprocess.DEVNULL)
                    for attempt in range(60):
                        if subprocess.run(['docker', 'exec', dbname, 'pg_isready', '-U', 'petclinic'], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
                            break
                        time.sleep(1)
                    else:
                        raise RuntimeError('Postgres did not become ready')
                    mapping = subprocess.check_output(['docker', 'port', dbname, '5432/tcp'], env=env, text=True).strip()
                    port = mapping.rsplit(':', 1)[1]
                    properties += ['-Dspring.datasource.url=jdbc:postgresql://127.0.0.1:' + port + '/petclinic',
                                   '-Dspring.datasource.username=petclinic', '-Dspring.datasource.password=local-study-only']
                    db_results[variant]['postgres_image'] = json.loads(subprocess.check_output(['docker', 'inspect', dbname], env=env))[0]['Image']
                name = prefix + '-' + variant + '-' + database
                names.append(name)
                cmd = ['docker', 'run', '--rm', '--name', name, '--network', 'host', '--cpus=2', '--memory=1g',
                       '--user', f'{os.getuid()}:{os.getgid()}', '--group-add', str(os.stat('/var/run/docker.sock').st_gid),
                       '-e', 'MAVEN_CONFIG=' + str(work / 'maven-home'), '-e', 'HOME=' + str(work),
                       '-e', 'TESTCONTAINERS_HOST_OVERRIDE=127.0.0.1',
                       '-v', '/var/run/docker.sock:/var/run/docker.sock', '-v', f'{work}:{work}', '-v', f'{REPO}:{REPO}', '-w', str(root), IMAGE,
                       'mvn', '-B', '-s', str(work / 'settings.xml'), '-Dmaven.repo.local=' + str(REPO),
                       'org.apache.maven.plugins:maven-surefire-plugin:3.5.4:test', '-Dtest=' + test,
                       '-DargLine=-Xmx512m -XX:ActiveProcessorCount=2', *properties]
                cmd += (['-Dspring.cache.caffeine.spec=maximumSize=1000,expireAfterWrite=3600s'] if variant == 'caffeine'
                        else ['-Dstudy.cache.ttl-seconds=3600', '-Dstudy.cache.max-entries=1000'])
                with (work / (variant + '-' + database + '-tests.log')).open('wb') as log:
                    subprocess.run(cmd, check=True, env=env, stdout=log, stderr=subprocess.STDOUT, timeout=600)
                report = root / ('target/surefire-reports/TEST-org.springframework.samples.petclinic.' + test + '.xml')
                node = ET.parse(report).getroot()
                counts = {k: int(node.attrib.get(k, 0)) for k in ['tests', 'failures', 'errors', 'skipped']}
                assert counts['tests'] == 2 and not sum(counts[k] for k in ['failures', 'errors', 'skipped']), counts
                db_results[variant][database] = counts
                if database == 'mysql':
                    image = json.loads(subprocess.check_output(['docker', 'image', 'inspect', 'mysql:26.10'], env=env))[0]
                    db_results[variant]['mysql_image'] = {'id': image['Id'], 'digests': image.get('RepoDigests', [])}
                assert source_hashes(root) == result['builds'][variant]['sources']
                (work / 'database-progress.json').write_text(json.dumps(db_results, indent=2) + '\n')
                print('PASS: ' + variant + ' ' + database + ' (2 tests, no skips)', flush=True)
                if database == 'postgres':
                    subprocess.run(['docker', 'rm', '-f', dbname], env=env, check=True, stdout=subprocess.DEVNULL)
        result['database_regression'] = db_results
        (work / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
    finally:
        for name in reversed(names):
            subprocess.run(['docker', 'rm', '-f', name], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        assert not subprocess.check_output(['docker', 'ps', '-aq', '--filter', 'name=' + prefix], env=env).strip()


if __name__ == '__main__':
    main()
