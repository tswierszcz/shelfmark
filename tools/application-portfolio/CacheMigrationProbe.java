import java.lang.reflect.*;
import java.net.URI;
import java.net.http.*;
import java.nio.file.*;
import java.security.MessageDigest;
import java.util.*;
import java.util.concurrent.*;
import org.springframework.boot.SpringApplication;
import org.springframework.cache.Cache;
import org.springframework.cache.CacheManager;
import org.springframework.context.ConfigurableApplicationContext;
import org.springframework.data.domain.Page;
import org.springframework.data.domain.PageRequest;
import org.springframework.data.domain.Pageable;
import org.springframework.jdbc.core.JdbcTemplate;
import jakarta.persistence.EntityManagerFactory;
import org.hibernate.SessionFactory;

/** Observes the same real repository/controller under explicit experimental cache variants. */
public class CacheMigrationProbe {
    static void require(boolean value, String message) { CacheRuntimeProbe.require(value, message); }
    static Object call(Object o, String name) throws Exception { return CacheRuntimeProbe.call(o, name); }
    static List<String> snapshot(Object value) throws Exception {
        Collection<?> list = value instanceof Page<?> page ? page.getContent() : (Collection<?>)value;
        List<String> rows = new ArrayList<>();
        for (Object vet : list) {
            List<String> specialties = new ArrayList<>();
            for (Object s : (Collection<?>)call(vet, "getSpecialties")) specialties.add(call(s, "getName").toString());
            Collections.sort(specialties);
            rows.add(call(vet, "getId") + ":" + call(vet, "getFirstName") + ":" + call(vet, "getLastName") + ":" + specialties);
        }
        Collections.sort(rows);
        return rows;
    }
    static Object query(Object repo, Method method) throws Exception { return method.invoke(repo); }
    static Map<String, Object> regression(ConfigurableApplicationContext app, Cache cache, SessionFactory sf) throws Exception {
        Class<?> type = Class.forName("org.springframework.samples.petclinic.vet.VetRepository");
        Object repo = app.getBean(type);
        Method all = type.getMethod("findAll"), paged = type.getMethod("findAll", Pageable.class);
        cache.clear(); sf.getStatistics().clear();
        Object cold = query(repo, all);
        List<String> expected = snapshot(cold);
        require(expected.size() == 6, "Expected six upstream seeded vets");
        long coldSql = sf.getStatistics().getPrepareStatementCount();
        Object warm = query(repo, all);
        require(cold == warm, "Reference semantics changed");
        require(expected.equals(snapshot(warm)), "Warm repository response changed");
        long warmSql = sf.getStatistics().getPrepareStatementCount() - coldSql;
        require(coldSql > 0 && warmSql == 0, "Warm all-vets read must avoid SQL");
        List<List<String>> pages = new ArrayList<>();
        for (int i = 0; i < 3; i++) {
            Object p = paged.invoke(repo, PageRequest.of(i, 2));
            require(((Page<?>)p).getTotalElements() == 6, "Pagination total changed");
            pages.add(snapshot(p));
            long before = sf.getStatistics().getPrepareStatementCount();
            require(p == paged.invoke(repo, PageRequest.of(i, 2)), "Cached page reference changed");
            require(sf.getStatistics().getPrepareStatementCount() == before, "Warm page executed SQL");
        }
        List<String> flattened = pages.stream().flatMap(Collection::stream).sorted().toList();
        require(expected.equals(flattened), "Paged and unpaged data differ");
        cache.put("null-probe", null);
        require(cache.get("null-probe") != null && cache.get("null-probe").get() == null, "Spring null caching changed");
        JdbcTemplate jdbc = app.getBean(JdbcTemplate.class);
        Object first = ((Collection<?>)cold).iterator().next();
        Integer id = (Integer)call(first, "getId");
        String oldName = call(first, "getFirstName").toString();
        try {
            require(jdbc.update("update vets set first_name=? where id=?", "CacheStudy", id) == 1, "Probe update failed");
            require(expected.equals(snapshot(query(repo, all))), "Unexpected implicit refresh after external DB write");
            cache.clear();
            long before = sf.getStatistics().getQueryExecutionCount();
            List<String> refreshed = snapshot(query(repo, all));
            require(!refreshed.equals(expected), "Explicit invalidation did not refresh data");
            require(sf.getStatistics().getQueryExecutionCount() > before, "Invalidation did not restore query");
        } finally {
            jdbc.update("update vets set first_name=? where id=?", oldName, id);
            cache.clear();
        }
        return Map.of("rows", expected, "pages", pages, "cold_sql", coldSql, "warm_sql", warmSql,
                      "reference_semantics", true, "null_cached", true, "external_update_stale_until_clear", true,
                      "explicit_clear_refreshes", true);
    }
    static Map<String, Object> traffic(ConfigurableApplicationContext app, Cache cache, SessionFactory sf) throws Exception {
        int port = Integer.parseInt(app.getEnvironment().getProperty("local.server.port"));
        HttpClient client = HttpClient.newHttpClient();
        HttpRequest request = HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + port + "/vets")).header("Accept", "application/json").timeout(java.time.Duration.ofSeconds(10)).GET().build();
        HttpResponse<String> baseline = client.send(request, HttpResponse.BodyHandlers.ofString());
        require(baseline.statusCode() == 200, "Actual vets HTTP failed");
        String expected = baseline.body();
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("http_json_sha256", HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(expected.getBytes(java.nio.charset.StandardCharsets.UTF_8))));
        ExecutorService pool = Executors.newFixedThreadPool(8);
        try {
            cache.clear(); sf.getStatistics().clear();
            CountDownLatch start = new CountDownLatch(1);
            List<Future<Boolean>> misses = new ArrayList<>();
            for (int i = 0; i < 8; i++) misses.add(pool.submit(() -> {
                start.await();
                HttpResponse<String> r = client.send(request, HttpResponse.BodyHandlers.ofString());
                return r.statusCode() == 200 && expected.equals(r.body());
            }));
            start.countDown();
            for (Future<Boolean> r : misses) require(r.get(), "Concurrent cold response changed");
            out.put("cold_concurrent_requests", 8);
            out.put("cold_concurrent_queries", sf.getStatistics().getQueryExecutionCount());
            out.put("cold_concurrent_sql", sf.getStatistics().getPrepareStatementCount());
            client.send(request, HttpResponse.BodyHandlers.discarding());
            sf.getStatistics().clear();
            List<Future<List<Long>>> jobs = new ArrayList<>();
            long started = System.nanoTime();
            for (int thread = 0; thread < 8; thread++) jobs.add(pool.submit(() -> {
                List<Long> timings = new ArrayList<>();
                for (int i = 0; i < 50; i++) {
                    long t = System.nanoTime();
                    HttpResponse<String> r = client.send(request, HttpResponse.BodyHandlers.ofString());
                    require(r.statusCode() == 200 && expected.equals(r.body()), "Warm HTTP response changed");
                    timings.add(System.nanoTime() - t);
                }
                return timings;
            }));
            List<Long> timings = new ArrayList<>();
            for (Future<List<Long>> job : jobs) timings.addAll(job.get());
            Collections.sort(timings);
            out.put("warm_requests", timings.size());
            out.put("warm_clients", 8);
            out.put("warm_seconds", (System.nanoTime() - started) / 1e9);
            out.put("client_p50_ms", timings.get(timings.size() / 2) / 1e6);
            out.put("client_p95_ms", timings.get((int)(timings.size() * .95) - 1) / 1e6);
            out.put("warm_sql", sf.getStatistics().getPrepareStatementCount());
            out.put("errors", 0);
            require(sf.getStatistics().getPrepareStatementCount() == 0, "Warm HTTP workload executed SQL");
        } finally {
            pool.shutdownNow();
        }
        return out;
    }
    public static void main(String[] args) throws Exception {
        String mode = args[0], output = args[1];
        try (ConfigurableApplicationContext app = SpringApplication.run(Class.forName("org.springframework.samples.petclinic.PetClinicApplication"), Arrays.copyOfRange(args, 2, args.length))) {
            CacheManager manager = app.getBean(CacheManager.class);
            Cache cache = Objects.requireNonNull(manager.getCache("vets"));
            Map<String, Object> out = new LinkedHashMap<>();
            out.put("manager", manager.getClass().getName());
            out.put("policy", CacheRuntimeProbe.policy(cache));
            if (!(cache.getNativeCache() instanceof javax.cache.Cache<?, ?>)) {
                Object p = call(cache.getNativeCache(), "policy");
                Optional<?> ev = (Optional<?>)call(p, "eviction"), expiry = (Optional<?>)call(p, "expireAfterWrite");
                out.put("maximum_entries", ev.isPresent() ? call(ev.get(), "getMaximum") : null);
                out.put("ttl_seconds", expiry.isPresent() ? CacheRuntimeProbe.call(expiry.get(), "getExpiresAfter", new Class<?>[]{TimeUnit.class}, TimeUnit.SECONDS) : null);
            } else {
                javax.cache.Cache<?, ?> jc = (javax.cache.Cache<?, ?>)cache.getNativeCache();
                out.put("store_by_value", jc.getConfiguration(javax.cache.configuration.Configuration.class).isStoreByValue());
            }
            Object marker = new Object();
            cache.put("identity-probe", marker);
            require(cache.get("identity-probe").get() == marker, "Cache must preserve object identity");
            SessionFactory sf = app.getBean(EntityManagerFactory.class).unwrap(SessionFactory.class);
            require(!sf.getSessionFactoryOptions().isSecondLevelCacheEnabled(), "Migration unexpectedly enabled Hibernate L2");
            out.put("hibernate_l2_enabled", false);
            if (mode.equals("ttl")) {
                Class<?> type = Class.forName("org.springframework.samples.petclinic.vet.VetRepository");
                Object repo = app.getBean(type);
                Method all = type.getMethod("findAll");
                cache.clear();
                List<String> expected = snapshot(query(repo, all));
                Thread.sleep(1500);
                sf.getStatistics().clear();
                require(snapshot(query(repo, all)).equals(expected), "Expiry changed repository data");
                require(sf.getStatistics().getQueryExecutionCount() > 0, "Expired repository value did not reload");
                out.put("ttl_reload_queries", sf.getStatistics().getQueryExecutionCount());
            } else if (mode.equals("capacity")) {
                cache.clear();
                for (int i = 0; i < 200; i++) cache.put("capacity-" + i, "value");
                boolean maintenance = !(cache.getNativeCache() instanceof javax.cache.Cache<?, ?>);
                if (maintenance) call(cache.getNativeCache(), "cleanUp");
                int retained = 0;
                for (int i = 0; i < 200; i++) if (cache.get("capacity-" + i) != null) retained++;
                require(retained > 0 && retained <= 10, "Capacity limit failed");
                out.put("capacity_writes", 200); out.put("capacity_retained", retained);
                out.put("explicit_native_maintenance", maintenance);
            } else {
                out.put("regression", regression(app, cache, sf));
                out.put("traffic", traffic(app, cache, sf));
            }
            Files.writeString(Path.of(output), CacheRuntimeProbe.json(out) + "\n");
        }
        System.exit(0);
    }
}
