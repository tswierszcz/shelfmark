#!/usr/bin/env python3
"""Compare Petclinic Caffeine and Ehcache under an explicit research-only cache contract."""
import argparse
from datetime import datetime, timezone
import difflib
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import time
import urllib.request
import uuid

from cache_runtime import command, source_hashes, REPO

HERE = Path(__file__).resolve().parent
IMAGE = 'maven@sha256:f58d59b6273e785ac0a4477f6e9b5ba1d7731c75b906c0f7b34076f1851318cc'
CONFIG = 'src/main/java/org/springframework/samples/petclinic/system/CacheConfiguration.java'


def migrate(root):
    originals = {p: (root / p).read_text() for p in ['pom.xml', CONFIG]}
    old = '''      <groupId>com.github.ben-manes.caffeine</groupId>
      <artifactId>caffeine</artifactId>
      <scope>runtime</scope>'''
    new = '''      <groupId>org.ehcache</groupId>
      <artifactId>ehcache</artifactId>
      <version>3.10.8</version>
      <classifier>jakarta</classifier>'''
    assert originals['pom.xml'].count(old) == 1
    (root / 'pom.xml').write_text(originals['pom.xml'].replace(old, new))
    source = originals[CONFIG]
    source = source.replace('import javax.cache.configuration.MutableConfiguration;', '''import java.time.Duration;
import org.springframework.beans.factory.annotation.Value;
import org.ehcache.config.builders.CacheConfigurationBuilder;
import org.ehcache.config.builders.ExpiryPolicyBuilder;
import org.ehcache.config.builders.ResourcePoolsBuilder;
import org.ehcache.jsr107.Eh107Configuration;''')
    source = source.replace('class CacheConfiguration {', '''class CacheConfiguration {

	@Value("${study.cache.ttl-seconds:3600}")
	private long ttlSeconds;

	@Value("${study.cache.max-entries:1000}")
	private long maxEntries;''')
    old = 'return new MutableConfiguration<>().setStatisticsEnabled(true);'
    assert source.count(old) == 1
    source = source.replace(old, '''return Eh107Configuration.fromEhcacheCacheConfiguration(
			CacheConfigurationBuilder.newCacheConfigurationBuilder(Object.class, Object.class,
				ResourcePoolsBuilder.heap(maxEntries))
				.withExpiry(ExpiryPolicyBuilder.timeToLiveExpiration(Duration.ofSeconds(ttlSeconds)))
				.build());''')
    # Explain the changed configuration in the patch; do not retain the old statistics claim.
    source = source.replace('creates the used cache for the application and enables statistics that become\n * accessible via JMX.', 'creates the application cache with an explicit research-only TTL and heap limit.')
    start = source.index('\t/**\n\t * Create a simple configuration')
    end = source.index('\tprivate javax.cache.configuration.Configuration', start)
    source = source[:start] + '\t/** Research contract; native heap storage preserves object references. */\n' + source[end:]
    (root / CONFIG).write_text(source)
    return ''.join(''.join(difflib.unified_diff(text.splitlines(True), (root / p).read_text().splitlines(True), fromfile='a/' + p, tofile='b/' + p, n=0)) for p, text in originals.items())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archives', type=Path, help='Reuse the original Petclinic archive after SHA-256 verification')
    args = parser.parse_args()
    work = Path(tempfile.mkdtemp(prefix='shelfmark-cache-migration-'))
    env = {k: v for k, v in os.environ.items() if k in ['PATH', 'HOME', 'LANG', 'LC_ALL', 'TMPDIR']}
    prefix = 'cache-migration-' + uuid.uuid4().hex[:10]
    names = []
    print('Artifacts: ' + str(work), flush=True)
    project = next(p for p in json.loads((HERE / 'manifest.json').read_text())['projects'] if p['name'] == 'petclinic')
    archive = work / 'petclinic.tar.gz'
    if args.archives:
        archive.write_bytes((args.archives / archive.name).read_bytes())
    else:
        with urllib.request.urlopen(project['source_url'], timeout=90) as response:
            archive.write_bytes(response.read())
    assert hashlib.sha256(archive.read_bytes()).hexdigest() == project['source_sha256']
    (work / 'settings.xml').write_text('<settings xmlns="http://maven.apache.org/SETTINGS/1.2.0"/>\n')

    def container(name, root):
        names.append(name)
        return ['docker', 'run', '--rm', '--name', name, '--network', 'host', '--user', f'{os.getuid()}:{os.getgid()}',
                '-e', 'MAVEN_CONFIG=' + str(work / 'maven-home'), '-e', 'HOME=' + str(work),
                '-v', f'{work}:{work}', '-v', f'{REPO}:{REPO}', '-w', str(root), IMAGE]

    result = {'date': datetime.now(timezone.utc).isoformat(), 'toolchain_image': IMAGE,
              'revision': project['revision'], 'source_sha256': project['source_sha256'],
              'contract': {'status': 'research-only; not approved organizational policy', 'ttl_seconds': 3600,
                           'maximum_entries': 1000, 'store_by_reference': True, 'invalidation': 'explicit whole-cache clear',
                           'changes_upstream_default_policy': True},
              'launcher_sha256': {p: hashlib.sha256((HERE / p).read_bytes()).hexdigest() for p in ['CacheMigrationProbe.java', 'CacheRuntimeProbe.java']},
              'builds': {}, 'scenarios': {}, 'accepted_migrations': 0,
              'limitations': ['Local H2/backend context, no packaged artifact or browser build.',
                              '400 warm HTTP requests / 8 clients is a bounded smoke run, not a production benchmark.',
                              'Same policy does not prove identical eviction algorithms or concurrent cold-load behavior.',
                              'No business freshness SLA, multi-node invalidation or savings validated.']}
    try:
        roots, sources = {}, {}
        for variant in ['caffeine', 'ehcache']:
            destination = work / variant
            destination.mkdir()
            with tarfile.open(archive) as source:
                source.extractall(destination, filter='data')
            root, = destination.iterdir()
            original = source_hashes(root)
            if variant == 'ehcache':
                (work / 'migration.patch').write_text(migrate(root))
            before = source_hashes(root)
            changed = sorted(p for p in original if original[p] != before[p])
            assert changed == (sorted(['pom.xml', CONFIG]) if variant == 'ehcache' else [])
            sources[variant] = before
            roots[variant] = root
            cp = work / (variant + '.classpath')
            build = ['mvn', '-B', '-s', str(work / 'settings.xml'), '-Dmaven.repo.local=' + str(REPO),
                     'org.apache.maven.plugins:maven-resources-plugin:3.3.1:resources',
                     'org.apache.maven.plugins:maven-compiler-plugin:3.14.1:compile',
                     'org.apache.maven.plugins:maven-dependency-plugin:3.9.0:build-classpath',
                     '-DincludeScope=runtime', '-Dmdep.outputFile=' + str(cp)]
            with (work / (variant + '.build.log')).open('wb') as log:
                subprocess.run(container(prefix + '-build-' + variant, root) + build, env=env, check=True, stdout=log, stderr=subprocess.STDOUT, timeout=600)
            assert before == source_hashes(root)
            deps = cp.read_text().strip().split(':')
            assert not any('/junit/' in p or '/org/testcontainers/' in p or '/spring-boot-test/' in p for p in deps)
            artifacts = {str(Path(p).relative_to(REPO)): hashlib.sha256(Path(p).read_bytes()).hexdigest() for p in deps}
            if variant == 'ehcache':
                assert not any('/caffeine/' in p for p in artifacts), 'Old cache engine remains in candidate'
            probe = work / (variant + '-probe')
            probe.mkdir()
            for name in result['launcher_sha256']:
                (probe / name).write_bytes((HERE / name).read_bytes())
            with (work / (variant + '.probe-build.log')).open('wb') as log:
                subprocess.run(container(prefix + '-javac-' + variant, root) + ['javac', '-proc:none', '-cp', cp.read_text().strip(), '-d', str(probe), *[str(probe / p) for p in result['launcher_sha256']]], env=env, check=True, stdout=log, stderr=subprocess.STDOUT, timeout=60)
            result['builds'][variant] = {'changed_source_files': changed, 'source_files': before, 'runtime_artifacts': artifacts, 'build_command': build}
            print('Compiled: ' + variant, flush=True)
        scenarios = [('original', 'caffeine', 'baseline', None, None),
                     ('caffeine-contract', 'caffeine', 'baseline', 3600, 1000),
                     ('ehcache-contract', 'ehcache', 'baseline', 3600, 1000),
                     ('caffeine-ttl', 'caffeine', 'ttl', 1, 1000), ('ehcache-ttl', 'ehcache', 'ttl', 1, 1000),
                     ('caffeine-capacity', 'caffeine', 'capacity', 3600, 10), ('ehcache-capacity', 'ehcache', 'capacity', 3600, 10)]
        for scenario, variant, mode, ttl, maximum in scenarios:
            root = roots[variant]
            cp = str(work / (variant + '-probe')) + ':' + str(root / 'target/classes') + ':' + (work / (variant + '.classpath')).read_text().strip()
            options = ['--server.address=127.0.0.1', '--server.port=0', '--spring.docker.compose.enabled=false',
                       '--spring.jpa.properties.hibernate.generate_statistics=true', '--management.endpoints.web.exposure.include=health',
                       '--logging.level.org.hibernate.stat=OFF', '--logging.level.org.hibernate.engine.internal.StatisticalLoggingSessionEventListener=OFF']
            if ttl is not None:
                options += (['--spring.cache.caffeine.spec=maximumSize=' + str(maximum) + ',expireAfterWrite=' + str(ttl) + 's'] if variant == 'caffeine'
                            else ['--study.cache.ttl-seconds=' + str(ttl), '--study.cache.max-entries=' + str(maximum)])
            out = work / (scenario + '.json')
            started = time.monotonic()
            with (work / (scenario + '.log')).open('wb') as log:
                subprocess.run(container(prefix + '-' + scenario, root) + ['java', '-Dspring.devtools.restart.enabled=false', '-cp', cp, 'CacheMigrationProbe', mode, str(out), *options], env=env, check=True, stdout=log, stderr=subprocess.STDOUT, timeout=180)
            observed = json.loads(out.read_text())
            if variant == 'caffeine':
                assert observed['maximum_entries'] == maximum and observed['ttl_seconds'] == ttl
            else:
                assert observed['policy']['heap_entries'] == maximum and not observed['store_by_value']
                assert observed['policy']['creation_ttl'] == ('PT1H' if ttl == 3600 else 'PT1S')
            result['scenarios'][scenario] = {'result': 'pass', 'seconds': round(time.monotonic() - started, 3), **observed}
            print('PASS: ' + scenario, flush=True)
        baselines = [result['scenarios'][n] for n in ['original', 'caffeine-contract', 'ehcache-contract']]
        assert all(s['regression']['rows'] == baselines[0]['regression']['rows'] and s['regression']['pages'] == baselines[0]['regression']['pages'] for s in baselines)
        assert len({s['traffic']['http_json_sha256'] for s in baselines}) == 1
        old, new = (set(result['builds'][v]['runtime_artifacts']) for v in ['caffeine', 'ehcache'])
        result['inventory_delta'] = {'removed_jars': sorted(old - new), 'added_jars': sorted(new - old), 'old_jars': len(old), 'new_jars': len(new)}
        reference = json.loads((HERE.parents[1] / 'context/changes/cache-runtime-study/results.json').read_text())
        artifact = 'org/ehcache/ehcache/3.10.8/ehcache-3.10.8-jakarta.jar'
        reference_hash = next(p['sha256'] for p in reference['runtime_dependencies']['jhipster'] if p['artifact'] == artifact)
        assert result['builds']['ehcache']['runtime_artifacts'][artifact] == reference_hash
        result['same_ehcache_artifact_as_jhipster'] = True
        result['comparison_scope'] = 'Two inspected applications; cache engines 2 to 1 after the experimental Petclinic migration. This is not a measured organization-wide rollout.'
        for variant, root in roots.items():
            assert source_hashes(root) == sources[variant]
        result['result'] = 'pass'
        result['migration_patch_sha256'] = hashlib.sha256((work / 'migration.patch').read_bytes()).hexdigest()
        (work / 'results.json').write_text(json.dumps(result, indent=2) + '\n')
        print('PASS: migration comparison; results: ' + str(work / 'results.json'), flush=True)
    finally:
        for name in reversed(names):
            subprocess.run(['docker', 'rm', '-f', name], env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        assert not command(['docker', 'ps', '-aq', '--filter', 'name=' + prefix], env=env), 'Study containers remain'


if __name__ == '__main__':
    main()
