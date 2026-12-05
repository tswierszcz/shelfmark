#!/usr/bin/env python3
"""Repeated local Petclinic cache evaluation; preserves historical migration measurements."""
import argparse
from datetime import datetime, timezone
import difflib
import hashlib
import json
import os
from pathlib import Path
import statistics
import subprocess
import tarfile
import tempfile
import urllib.request
import uuid
import xml.etree.ElementTree as ET

from cache_migration import migrate, IMAGE, CONFIG
from cache_runtime import source_hashes, REPO

HERE = Path(__file__).resolve().parent


def evaluation_migrate(root):
    originals = {p: (root / p).read_text() for p in ['pom.xml', CONFIG]}
    migrate(root)
    source = (root / CONFIG).read_text()
    source = source.replace('import org.springframework.boot.cache.autoconfigure.JCacheManagerCustomizer;',
                            'import org.ehcache.jsr107.EhcacheCachingProvider;')
    old = '\t@Bean\n\tpublic JCacheManagerCustomizer petclinicCacheConfigurationCustomizer() {\n\t\treturn cm -> cm.createCache("vets", cacheConfiguration());\n\t}'
    new = '\t@Bean(destroyMethod = "close")\n\tpublic javax.cache.CacheManager petclinicCacheManager() {\n\t\tvar manager = new EhcacheCachingProvider().getCacheManager();\n\t\tmanager.createCache("vets", cacheConfiguration());\n\t\treturn manager;\n\t}'
    assert source.count(old) == 1
    (root / CONFIG).write_text(source.replace(old, new))
    return ''.join(''.join(difflib.unified_diff(text.splitlines(True), (root / p).read_text().splitlines(True),
                    fromfile='a/' + p, tofile='b/' + p, n=0)) for p, text in originals.items())


def reports(root):
    suites = []
    for path in sorted((root / 'target/surefire-reports').glob('TEST-*.xml')):
        node = ET.parse(path).getroot()
        cases = node.findall('testcase')
        suites.append({'name': node.attrib['name'], 'tests': len(cases),
                       **{k: sum(c.find(tag) is not None for c in cases) for k, tag in [('failures', 'failure'), ('errors', 'error'), ('skipped', 'skipped')]}})
    assert suites and sum(s['tests'] for s in suites) > 0, 'No regression tests executed'
    assert not sum(s[k] for s in suites for k in ['failures', 'errors']), suites
    return suites


def assess(result):
    summary = result['summary']
    checks = {}
    paired = {}
    for phase in ['hot', 'churn']:
        a, b = summary['caffeine'][phase], summary['ehcache'][phase]
        checks[phase + '_throughput'] = b['operations_per_second']['median'] >= .9 * a['operations_per_second']['median']
        checks[phase + '_p95'] = b['p95_ms']['median'] <= 1.1 * a['p95_ms']['median']
        checks[phase + '_peak_rss'] = b['sampled_peak_rss_bytes']['median'] <= 1.1 * a['sampled_peak_rss_bytes']['median']
        paired[phase] = []
        for pair in sorted({r['pair'] for r in result['runs']}):
            rows = {r['variant']: r[phase] for r in result['runs'] if r['pair'] == pair}
            paired[phase].append({'pair': pair, **{key + '_ehcache_over_caffeine': rows['ehcache'][key] / rows['caffeine'][key]
                                                 for key in ['operations_per_second', 'p95_ms', 'sampled_peak_rss_bytes']}})
    checks['retained_heap_increase'] = summary['ehcache']['retained_heap_delta_bytes']['median'] - summary['caffeine']['retained_heap_delta_bytes']['median'] <= 16 * 1024 * 1024
    checks['same_http_payload'] = len({r['http_json_sha256'] for r in result['runs']}) == 1
    checks['same_original_regression'] = all(r['regression']['rows'] == result['runs'][0]['regression']['rows'] and r['regression']['pages'] == result['runs'][0]['regression']['pages'] for r in result['runs'])
    checks['workload_exercised'] = all(r['retained_probe_pages'] == 1000 and r['dataset_rows'] == 10000 and r['hot']['sql'] == 0 and r['churn']['operations'] >= 10000 and r['churn']['sql'] > 0 for r in result['runs'])
    checks['zero_errors'] = all(r[p]['errors'] == 0 for r in result['runs'] for p in ['hot', 'churn'])
    checks['h2_regression'] = all(not sum(s[k] for s in b['h2_tests'] for k in ['failures', 'errors', 'skipped']) for b in result['builds'].values())
    if 'database_regression' in result:
        checks['external_database_regression'] = all(result['database_regression'][v][db]['tests'] == 2 and not sum(result['database_regression'][v][db][k] for k in ['failures', 'errors', 'skipped']) for v in ['caffeine', 'ehcache'] for db in ['postgres', 'mysql'])
    if 'lifecycle_regression' in result:
        checks['lifecycle_regression'] = result['lifecycle_regression']['result'] == 'pass'
    result['assessment'] = {'checks': checks, 'paired_ratios': paired,
                            'decision': 'reject migration for this workload' if not all(checks.values()) else 'passes local thresholds; business benefit remains unproven',
                            'thresholds': {'throughput_ratio_min': .9, 'p95_ratio_max': 1.1, 'peak_rss_ratio_max': 1.1,
                                           'retained_heap_increase_max_bytes': 16 * 1024 * 1024}}
    result['runtime_inventory'] = {v: {'jars': len(b['runtime_artifacts']),
          'jar_bytes': sum((REPO / p).stat().st_size for p in b['runtime_artifacts'])} for v, b in result['builds'].items()}
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archives', type=Path)
    parser.add_argument('--summarize', type=Path, help='Recompute threshold assessment for an existing results.json')
    parser.add_argument('--pairs', type=int, default=4, help='Even number of paired fresh-JVM repetitions (minimum 4)')
    args = parser.parse_args()
    if args.summarize:
        path = args.summarize / 'results.json'
        result = json.loads(path.read_text())
        for variant in ['caffeine', 'ehcache']:
            root, = (args.summarize / variant).iterdir()
            result['builds'][variant]['h2_tests'] = [s for s in reports(root) if not s['name'].endswith(('PostgresIntegrationTests', 'MySqlIntegrationTests'))]
        path.write_text(json.dumps(assess(result), indent=2) + '\n')
        return
    assert args.pairs >= 4 and args.pairs % 2 == 0
    work = Path(tempfile.mkdtemp(prefix='shelfmark-cache-evaluation-'))
    print('Artifacts: ' + str(work), flush=True)
    env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
    prefix = 'cache-evaluation-' + uuid.uuid4().hex[:10]
    names = []
    REPO.mkdir(exist_ok=True)
    project = next(p for p in json.loads((HERE / 'manifest.json').read_text())['projects'] if p['name'] == 'petclinic')
    archive = work / 'petclinic.tar.gz'
    if args.archives:
        archive.write_bytes((args.archives / archive.name).read_bytes())
    else:
        with urllib.request.urlopen(project['source_url'], timeout=90) as response:
            archive.write_bytes(response.read())
    assert hashlib.sha256(archive.read_bytes()).hexdigest() == project['source_sha256']
    (work / 'settings.xml').write_text('<settings xmlns="http://maven.apache.org/SETTINGS/1.2.0"/>\n')
    result = {'date': datetime.now(timezone.utc).isoformat(), 'source': project,
              'image': IMAGE, 'contract': {'status': 'research-only', 'ttl_seconds': 3600, 'maximum_entries': 1000,
              'invalidation': 'explicit whole-cache clear', 'store_by_reference': True},
              'resources': {'cpus': 2, 'memory_bytes': 1073741824, 'jvm': ['-Xms256m', '-Xmx512m', '-XX:+UseG1GC', '-XX:ActiveProcessorCount=2']},
              'method': {'pairs': args.pairs, 'order': 'AB then BA, repeated', 'dataset': '10000 deterministic synthetic vets; no specialties',
                         'hot_http_cached_keys': 1, 'churn_pages': 2000, 'page_size': 5, 'clients': 8, 'warmup_seconds': 5, 'phase_seconds': 15,
                         'memory': 'Quiescent forced-GC retained heap and Linux RSS; 1000 cached real repository pages. Peak sampled every 100ms.',
                         'scope': 'Hot HTTP JSON full list; churn direct paginated repository calls. Local H2 and co-located HTTP client; not production capacity.'},
              'probe_sha256': {}, 'builds': {}, 'runs': [], 'accepted_migrations': 0,
              'host': {'kernel': os.uname().release, 'machine': os.uname().machine,
                       'cpu_model': next(line.split(':', 1)[1].strip() for line in Path('/proc/cpuinfo').read_text().splitlines() if line.startswith('model name'))}}
    for name in ['CacheRuntimeProbe.java', 'CacheMigrationProbe.java', 'CacheEvaluationProbe.java']:
        (work / name).write_bytes((HERE / name).read_bytes())
        result['probe_sha256'][name] = hashlib.sha256((work / name).read_bytes()).hexdigest()

    def docker(name, root, socket=False):
        names.append(name)
        cmd = ['docker', 'run', '--rm', '--name', name, '--network', 'host', '--cpus=2', '--memory=1g',
               '--user', f'{os.getuid()}:{os.getgid()}', '-e', 'MAVEN_CONFIG=' + str(work / 'maven-home'), '-e', 'HOME=' + str(work),
               '-v', f'{work}:{work}', '-v', f'{REPO}:{REPO}', '-w', str(root)]
        if socket:
            cmd += ['--group-add', str(os.stat('/var/run/docker.sock').st_gid), '-v', '/var/run/docker.sock:/var/run/docker.sock',
                    '-e', 'TESTCONTAINERS_HOST_OVERRIDE=127.0.0.1']
        return cmd + [IMAGE]

    def run(name, root, command, timeout=1200, socket=False):
        with (work / (name + '.log')).open('wb') as log:
            subprocess.run(docker(prefix + '-' + name, root, socket) + command, env=env, check=True,
                           stdout=log, stderr=subprocess.STDOUT, timeout=timeout)

    try:
        roots = {}
        for variant in ['caffeine', 'ehcache']:
            destination = work / variant
            destination.mkdir()
            with tarfile.open(archive) as source:
                source.extractall(destination, filter='data')
            root, = destination.iterdir()
            roots[variant] = root
            original = source_hashes(root)
            if variant == 'ehcache':
                (work / 'migration.patch').write_text(evaluation_migrate(root))
            before = source_hashes(root)
            cp = work / (variant + '.classpath')
            mvn = ['mvn', '-B', '-s', str(work / 'settings.xml'), '-Dmaven.repo.local=' + str(REPO)]
            build = mvn + ['org.apache.maven.plugins:maven-resources-plugin:3.3.1:resources',
                           'org.apache.maven.plugins:maven-compiler-plugin:3.14.1:compile',
                           'org.apache.maven.plugins:maven-dependency-plugin:3.9.0:build-classpath',
                           '-DincludeScope=runtime', '-Dmdep.outputFile=' + str(cp)]
            run(variant + '-build', root, build)
            artifacts = {str(Path(p).relative_to(REPO)): hashlib.sha256(Path(p).read_bytes()).hexdigest() for p in cp.read_text().strip().split(':')}
            assert not any('/junit/' in p or '/org/testcontainers/' in p for p in artifacts)
            if variant == 'ehcache':
                assert not any('/caffeine/' in p for p in artifacts)
            # Execute every H2 test class, including HTTP integration and concurrent writes.
            # External-database tests are separate, so skipped Docker assumptions cannot hide them.
            policy = (['-Dspring.cache.caffeine.spec=maximumSize=1000,expireAfterWrite=3600s'] if variant == 'caffeine'
                      else ['-Dstudy.cache.ttl-seconds=3600', '-Dstudy.cache.max-entries=1000'])
            tests = mvn + ['org.apache.maven.plugins:maven-resources-plugin:3.3.1:testResources',
                           'org.apache.maven.plugins:maven-compiler-plugin:3.14.1:testCompile',
                           'org.apache.maven.plugins:maven-surefire-plugin:3.5.4:test',
                           '-Dtest=*,!PostgresIntegrationTests,!MySqlIntegrationTests', '-Dspring.docker.compose.enabled=false',
                           '-DargLine=-Xmx512m -XX:ActiveProcessorCount=2'] + policy
            run(variant + '-h2-tests', root, tests)
            h2 = reports(root)
            assert not sum(s['skipped'] for s in h2), 'Unexpected skipped H2 tests'
            print('PASS: ' + variant + ' H2 regression', flush=True)
            probe = work / (variant + '-probe')
            probe.mkdir()
            for name in ['CacheRuntimeProbe.java', 'CacheMigrationProbe.java', 'CacheEvaluationProbe.java']:
                (probe / name).write_bytes((work / name).read_bytes())
            run(variant + '-javac', root, ['javac', '-proc:none', '-cp', cp.read_text().strip(), '-d', str(probe), *[str(p) for p in sorted(probe.glob('*.java'))]])
            assert before == source_hashes(root), 'Build/tests changed application sources'
            result['builds'][variant] = {'sources': before, 'runtime_artifacts': artifacts, 'h2_tests': h2,
                                         'changed_files': sorted(p for p in original if original[p] != before[p]), 'build_command': build, 'test_command': tests}
            (work / 'progress.json').write_text(json.dumps(result, indent=2) + '\n')
        for pair in range(args.pairs):
            order = ['caffeine', 'ehcache'] if pair % 2 == 0 else ['ehcache', 'caffeine']
            for variant in order:
                name = f'{pair + 1}-{variant}'
                root = roots[variant]
                cp = str(work / (variant + '-probe')) + ':' + str(root / 'target/classes') + ':' + (work / (variant + '.classpath')).read_text().strip()
                options = ['--server.address=127.0.0.1', '--server.port=0', '--spring.docker.compose.enabled=false',
                           '--spring.jpa.properties.hibernate.generate_statistics=true', '--logging.level.root=WARN',
                           '--logging.level.sql=WARN', '--logging.level.org.hibernate.stat=OFF',
                           '--logging.level.org.hibernate.engine.internal.StatisticalLoggingSessionEventListener=OFF']
                options += (['--spring.cache.caffeine.spec=maximumSize=1000,expireAfterWrite=3600s'] if variant == 'caffeine'
                            else ['--study.cache.ttl-seconds=3600', '--study.cache.max-entries=1000'])
                output = work / (name + '.json')
                run(name, root, ['java', *result['resources']['jvm'], '-Dspring.devtools.restart.enabled=false', '-cp', cp,
                                 'CacheEvaluationProbe', str(output), *options], timeout=300)
                observed = json.loads(output.read_text())
                result['runs'].append({'pair': pair + 1, 'variant': variant, **observed})
                (work / 'progress.json').write_text(json.dumps(result, indent=2) + '\n')
                print('PASS: ' + name, flush=True)
        result['summary'] = {}
        for variant in roots:
            rows = [r for r in result['runs'] if r['variant'] == variant]
            result['summary'][variant] = {}
            for phase in ['hot', 'churn']:
                result['summary'][variant][phase] = {key: {'median': statistics.median(values), 'min': min(values), 'max': max(values)}
                    for key in ['operations_per_second', 'p95_ms', 'p99_ms', 'sql', 'sampled_peak_rss_bytes']
                    for values in [[r[phase][key] for r in rows]]}
            deltas = [r['populated_cache_memory']['heap_used_bytes'] - r['empty_cache_memory']['heap_used_bytes'] for r in rows]
            result['summary'][variant]['retained_heap_delta_bytes'] = {'median': statistics.median(deltas), 'min': min(deltas), 'max': max(deltas)}
            assert result['builds'][variant]['sources'] == source_hashes(roots[variant])
        result['migration_patch_sha256'] = hashlib.sha256((work / 'migration.patch').read_bytes()).hexdigest()
        assess(result)
        result['result'] = 'pass'
        (work / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: evaluation; results: ' + str(work / 'results.json'), flush=True)
    finally:
        for name in reversed(names):
            subprocess.run(['docker', 'rm', '-f', name], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        assert not subprocess.check_output(['docker', 'ps', '-aq', '--filter', 'name=' + prefix], env=env).strip(), 'Evaluation containers remain'


if __name__ == '__main__':
    main()
