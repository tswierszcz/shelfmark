import java.lang.reflect.*;
import java.net.URI;
import java.net.http.*;
import java.nio.file.*;
import java.util.*;
import org.springframework.boot.SpringApplication;
import org.springframework.cache.Cache;
import org.springframework.cache.CacheManager;
import org.springframework.context.ConfigurableApplicationContext;
import jakarta.persistence.EntityManager;
import jakarta.persistence.EntityManagerFactory;
import org.hibernate.SessionFactory;

/** External observer: starts the real application, without replacing application beans. */
public class CacheRuntimeProbe {
    static Object call(Object o, String name, Class<?>[] types, Object... args) throws Exception {
        Method m = o.getClass().getMethod(name, types);
        m.setAccessible(true);
        return m.invoke(o, args);
    }
    static Object call(Object o, String name) throws Exception { return call(o, name, new Class<?>[0]); }
    static void require(boolean value, String message) { if (!value) throw new AssertionError(message); }
    static String json(Object o) {
        if (o == null) return "null";
        if (o instanceof Boolean || o instanceof Number) return o.toString();
        if (o instanceof Map<?, ?> m) return "{" + String.join(",", m.entrySet().stream().map(e -> json(e.getKey().toString()) + ":" + json(e.getValue())).toList()) + "}";
        if (o instanceof Collection<?> c) return "[" + String.join(",", c.stream().map(CacheRuntimeProbe::json).toList()) + "]";
        return "\"" + o.toString().replace("\\", "\\\\").replace("\"", "\\\"").replace("\n", "\\n").replace("\r", "\\r").replace("\t", "\\t") + "\"";
    }
    static Map<String, Object> policy(Cache cache) throws Exception {
        Map<String, Object> out = new LinkedHashMap<>();
        Object nativeCache = cache.getNativeCache();
        out.put("native_class", nativeCache.getClass().getName());
        if (nativeCache instanceof javax.cache.Cache<?, ?> jc) {
            Class<?> configClass = Class.forName("org.ehcache.jsr107.Eh107Configuration");
            Object config = jc.getConfiguration(configClass.asSubclass(javax.cache.configuration.Configuration.class));
            Object runtime = call(config, "unwrap", new Class<?>[]{Class.class}, Class.forName("org.ehcache.config.CacheRuntimeConfiguration"));
            Object expiry = call(runtime, "getExpiryPolicy");
            out.put("expiry_policy_class", expiry.getClass().getName());
            out.put("creation_ttl", call(expiry, "getExpiryForCreation", new Class<?>[]{Object.class, Object.class}, "probe", "value").toString());
            Object pools = call(runtime, "getResourcePools");
            Object heapType = Class.forName("org.ehcache.config.ResourceType$Core").getField("HEAP").get(null);
            Object heap = call(pools, "getPoolForResource", new Class<?>[]{Class.forName("org.ehcache.config.ResourceType")}, heapType);
            out.put("heap_entries", call(heap, "getSize"));
            out.put("heap_unit", call(heap, "getUnit").toString());
        } else {
            Object p = call(nativeCache, "policy");
            for (String name : List.of("eviction", "expireAfterWrite", "expireAfterAccess", "expireVariably")) {
                out.put(name + "_configured", ((Optional<?>)call(p, name)).isPresent());
            }
        }
        return out;
    }
    static Map<String, Object> applicationCache(ConfigurableApplicationContext app, Cache cache, SessionFactory sf, String kind) throws Exception {
        boolean pc = kind.equals("petclinic");
        Class<?> type = Class.forName(pc ? "org.springframework.samples.petclinic.vet.VetRepository" : "io.github.jhipster.sample.repository.UserRepository");
        Object repo = app.getBean(type);
        Method query = pc ? type.getMethod("findAll") : type.getMethod("findOneWithAuthoritiesByLogin", String.class);
        Object[] args = pc ? new Object[0] : new Object[]{"admin"};
        cache.clear(); sf.getStatistics().clear();
        Object cold = query.invoke(repo, args);
        long first = sf.getStatistics().getQueryExecutionCount();
        long firstSql = sf.getStatistics().getPrepareStatementCount();
        Object warm = query.invoke(repo, args);
        long second = sf.getStatistics().getQueryExecutionCount() - first;
        long secondSql = sf.getStatistics().getPrepareStatementCount() - firstSql;
        require(pc ? !((Collection<?>)cold).isEmpty() : ((Optional<?>)cold).isPresent(), "Expected upstream seeded data");
        require(first > 0 && second == 0 && secondSql == 0, "Repository warm read must avoid SQL/query execution");
        cache.clear();
        long before = sf.getStatistics().getQueryExecutionCount();
        query.invoke(repo, args);
        long afterClear = sf.getStatistics().getQueryExecutionCount() - before;
        require(afterClear > 0, "Clearing Spring cache must restore query execution");
        return Map.of("cold_queries", first, "cold_sql", firstSql, "warm_queries", second, "warm_sql", secondSql,
                      "queries_after_clear", afterClear, "same_reference", cold == warm);
    }
    static Map<String, Object> hibernate(EntityManagerFactory emf, SessionFactory sf, boolean enabled, Object jcacheManager) throws Exception {
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("second_level_enabled", enabled);
        out.put("query_cache_enabled", sf.getSessionFactoryOptions().isQueryCacheEnabled());
        if (!enabled) return out;
        Class<?> entity = Class.forName("io.github.jhipster.sample.domain.BankAccount");
        Object bean = entity.getConstructor().newInstance();
        entity.getMethod("setName", String.class).invoke(bean, "local-cache-study");
        entity.getMethod("setBalance", java.math.BigDecimal.class).invoke(bean, java.math.BigDecimal.ONE);
        EntityManager em = emf.createEntityManager();
        try { em.getTransaction().begin(); em.persist(bean); em.getTransaction().commit(); }
        finally { em.close(); }
        Object id = entity.getMethod("getId").invoke(bean);
        sf.getCache().evictEntityData(entity);
        sf.getStatistics().clear();
        for (int i = 0; i < 2; i++) {
            em = emf.createEntityManager();
            try { em.getTransaction().begin(); require(em.find(entity, id) != null, "Missing probe entity"); em.getTransaction().commit(); }
            finally { em.close(); }
            out.put(i == 0 ? "cold_sql" : "cumulative_warm_sql", sf.getStatistics().getPrepareStatementCount());
        }
        out.put("hits", sf.getStatistics().getSecondLevelCacheHitCount());
        out.put("misses", sf.getStatistics().getSecondLevelCacheMissCount());
        require(((Number)out.get("hits")).longValue() > 0, "Separate EntityManagers must produce an L2 cache hit");
        require(out.get("cold_sql").equals(out.get("cumulative_warm_sql")), "Warm L2 read must not add SQL");
        em = emf.createEntityManager();
        try { em.getTransaction().begin(); Object b = em.find(entity, id); entity.getMethod("setName", String.class).invoke(b, "updated-cache-study"); em.getTransaction().commit(); }
        finally { em.close(); }
        em = emf.createEntityManager();
        try { require(entity.getMethod("getName").invoke(em.find(entity, id)).equals("updated-cache-study"), "Stale entity after ORM update"); }
        finally { em.close(); }
        out.put("orm_update_visible", true);
        boolean shared = jcacheManager != null && sf.getProperties().get("hibernate.javax.cache.cache_manager") == jcacheManager;
        require(shared, "Hibernate and Spring must share the same JCache manager instance");
        out.put("entity_cache_manager_shared", shared);
        return out;
    }
    public static void main(String[] args) throws Exception {
        String kind = args[0], output = args[1];
        boolean ttl = args[2].equals("ttl");
        boolean capacity = args[2].equals("capacity");
        String main = kind.equals("petclinic") ? "org.springframework.samples.petclinic.PetClinicApplication" : "io.github.jhipster.sample.JhipsterSampleApplicationApp";
        try (ConfigurableApplicationContext app = SpringApplication.run(Class.forName(main), Arrays.copyOfRange(args, 3, args.length))) {
            Map<String, Object> out = new LinkedHashMap<>();
            CacheManager manager = app.getBean(CacheManager.class);
            String cacheName = kind.equals("petclinic") ? "vets" : "usersByLogin";
            Cache cache = Objects.requireNonNull(manager.getCache(cacheName));
            out.put("spring_cache_manager", manager.getClass().getName());
            out.put("spring_cache_names", new ArrayList<>(manager.getCacheNames()));
            out.put("policy", policy(cache));
            Map<String, String> providers = new LinkedHashMap<>();
            for (var entry : app.getBeansOfType(javax.cache.CacheManager.class).entrySet()) providers.put(entry.getKey(), entry.getValue().getCachingProvider().getClass().getName());
            out.put("jcache_provider_beans", providers);
            out.put("active_profiles", Arrays.asList(app.getEnvironment().getActiveProfiles()));
            int port = Integer.parseInt(app.getEnvironment().getProperty("local.server.port"));
            String health = kind.equals("petclinic") ? "/actuator/health" : "/management/health";
            int status = HttpClient.newHttpClient().send(HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + port + health)).GET().build(), HttpResponse.BodyHandlers.discarding()).statusCode();
            require(status == 200, "Expected healthy real HTTP server, got " + status);
            out.put("http_health_status", status);
            EntityManagerFactory emf = app.getBean(EntityManagerFactory.class);
            SessionFactory sf = emf.unwrap(SessionFactory.class);
            if (ttl) {
                cache.put("runtime-policy-probe", "value");
                require(cache.get("runtime-policy-probe") != null, "Immediate TTL read failed");
                Thread.sleep(1500);
                require(cache.get("runtime-policy-probe") == null, "TTL did not expire");
                out.put("short_ttl_expired", true);
            } else if (capacity) {
                cache.clear();
                for (int i = 0; i < 200; i++) cache.put("capacity-probe-" + i, "value");
                int retained = 0;
                for (int i = 0; i < 200; i++) if (cache.get("capacity-probe-" + i) != null) retained++;
                require(retained > 0 && retained <= 10, "Expected bounded entries after capacity eviction");
                out.put("capacity_writes", 200);
                out.put("capacity_retained", retained);
            } else {
                out.put("application_cache", applicationCache(app, cache, sf, kind));
                Object jcm = cache.getNativeCache() instanceof javax.cache.Cache<?, ?> ? call(manager, "getCacheManager") : null;
                out.put("hibernate", hibernate(emf, sf, sf.getSessionFactoryOptions().isSecondLevelCacheEnabled(), jcm));
            }
            Files.writeString(Path.of(output), json(out) + "\n");
        }
        System.exit(0);
    }
}
