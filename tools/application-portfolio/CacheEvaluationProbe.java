import java.lang.management.*;
import java.net.URI;
import java.net.http.*;
import java.nio.file.*;
import java.time.Duration;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicLong;
import org.springframework.boot.SpringApplication;
import org.springframework.cache.Cache;
import org.springframework.cache.CacheManager;
import org.springframework.context.ConfigurableApplicationContext;
import org.springframework.data.domain.PageRequest;
import org.springframework.data.domain.Pageable;
import org.springframework.jdbc.core.JdbcTemplate;
import jakarta.persistence.EntityManagerFactory;
import org.hibernate.SessionFactory;

/** Fixed local workload, not an enterprise workload or isolated cache microbenchmark. */
public class CacheEvaluationProbe {
    static void require(boolean value, String message) { CacheMigrationProbe.require(value, message); }
    static long rss() throws Exception {
        for (String line : Files.readAllLines(Path.of("/proc/self/status")))
            if (line.startsWith("VmRSS:")) return Long.parseLong(line.split("\\s+")[1]) * 1024;
        throw new IllegalStateException("No Linux RSS");
    }
    static Map<String, Object> memory() throws Exception {
        // Quiescent retained-heap observation; forced GC is outside timed traffic.
        for (int i = 0; i < 3; i++) { System.gc(); Thread.sleep(150); }
        return Map.of("heap_used_bytes", ManagementFactory.getMemoryMXBean().getHeapMemoryUsage().getUsed(),
                      "rss_bytes", rss());
    }
    static long gcCount() { return ManagementFactory.getGarbageCollectorMXBeans().stream().mapToLong(b -> Math.max(0, b.getCollectionCount())).sum(); }
    static long gcMillis() { return ManagementFactory.getGarbageCollectorMXBeans().stream().mapToLong(b -> Math.max(0, b.getCollectionTime())).sum(); }
    interface Operation { void run(int page) throws Exception; }
    static Map<String, Object> load(Operation operation, int pages, int seconds, SessionFactory sf) throws Exception {
        ExecutorService pool = Executors.newFixedThreadPool(8);
        CountDownLatch start = new CountDownLatch(1);
        AtomicLong peakHeap = new AtomicLong(), peakRss = new AtomicLong();
        ScheduledExecutorService sampler = Executors.newSingleThreadScheduledExecutor();
        sampler.scheduleAtFixedRate(() -> {
            peakHeap.accumulateAndGet(ManagementFactory.getMemoryMXBean().getHeapMemoryUsage().getUsed(), Math::max);
            try { peakRss.accumulateAndGet(rss(), Math::max); } catch (Exception e) { throw new RuntimeException(e); }
        }, 0, 100, TimeUnit.MILLISECONDS);
        List<Future<List<Long>>> jobs = new ArrayList<>();
        sf.getStatistics().clear();
        long gc0 = gcCount(), gcMs0 = gcMillis();
        com.sun.management.OperatingSystemMXBean os = (com.sun.management.OperatingSystemMXBean)ManagementFactory.getOperatingSystemMXBean();
        long cpu0 = os.getProcessCpuTime(), t0 = System.nanoTime();
        long deadline = t0 + TimeUnit.SECONDS.toNanos(seconds);
        try {
            for (int i = 0; i < 8; i++) {
                final int worker = i;
                jobs.add(pool.submit(() -> {
                    Random random = new Random(4100 + worker);
                    List<Long> timings = new ArrayList<>();
                    start.await();
                    while (System.nanoTime() < deadline) {
                        int page = random.nextInt(pages) + 1;
                        long before = System.nanoTime();
                        operation.run(page - 1);
                        timings.add(System.nanoTime() - before);
                    }
                    return timings;
                }));
            }
            start.countDown();
            List<Long> timings = new ArrayList<>();
            for (Future<List<Long>> job : jobs) timings.addAll(job.get());
            double elapsed = (System.nanoTime() - t0) / 1e9;
            Collections.sort(timings);
            require(!timings.isEmpty(), "No requests measured");
            Map<String, Object> out = new LinkedHashMap<>();
            out.put("operations", timings.size()); out.put("seconds", elapsed);
            out.put("operations_per_second", timings.size() / elapsed);
            out.put("p50_ms", timings.get(timings.size() / 2) / 1e6);
            out.put("p95_ms", timings.get((int)Math.ceil(timings.size() * .95) - 1) / 1e6);
            out.put("p99_ms", timings.get((int)Math.ceil(timings.size() * .99) - 1) / 1e6);
            out.put("sql", sf.getStatistics().getPrepareStatementCount());
            out.put("queries", sf.getStatistics().getQueryExecutionCount());
            out.put("gc_count", gcCount() - gc0); out.put("gc_ms", gcMillis() - gcMs0);
            out.put("process_cpu_seconds", (os.getProcessCpuTime() - cpu0) / 1e9);
            out.put("sampled_peak_heap_bytes", peakHeap.get()); out.put("sampled_peak_rss_bytes", peakRss.get());
            out.put("errors", 0); out.put("working_set_pages", pages);
            return out;
        } finally { pool.shutdownNow(); sampler.shutdownNow(); }
    }
    public static void main(String[] args) throws Exception {
        String output = args[0];
        try (ConfigurableApplicationContext app = SpringApplication.run(Class.forName("org.springframework.samples.petclinic.PetClinicApplication"), Arrays.copyOfRange(args, 1, args.length))) {
            Cache cache = Objects.requireNonNull(app.getBean(CacheManager.class).getCache("vets"));
            SessionFactory sf = app.getBean(EntityManagerFactory.class).unwrap(SessionFactory.class);
            Map<String, Object> out = new LinkedHashMap<>();
            out.put("regression", CacheMigrationProbe.regression(app, cache, sf));
            JdbcTemplate jdbc = app.getBean(JdbcTemplate.class);
            jdbc.update("delete from vet_specialties"); jdbc.update("delete from vets");
            jdbc.update("insert into vets(id,first_name,last_name) select x+1, 'Vet', 'Study' || lpad(cast(x as varchar),5,'0') from system_range(0,9999)");
            require(jdbc.queryForObject("select count(*) from vets", Integer.class) == 10000, "Wrong dataset");
            cache.clear();
            int port = Integer.parseInt(app.getEnvironment().getProperty("local.server.port"));
            String base = "http://127.0.0.1:" + port;
            HttpClient client = HttpClient.newHttpClient();
            HttpRequest request = HttpRequest.newBuilder(URI.create(base + "/vets")).header("Accept", "application/json").timeout(Duration.ofSeconds(15)).GET().build();
            HttpResponse<byte[]> baseline = client.send(request, HttpResponse.BodyHandlers.ofByteArray());
            require(baseline.statusCode() == 200, "Baseline JSON HTTP failed");
            byte[] expected = baseline.body();
            Operation http = ignored -> {
                HttpResponse<byte[]> response = client.send(request, HttpResponse.BodyHandlers.ofByteArray());
                require(response.statusCode() == 200 && Arrays.equals(expected, response.body()), "HTTP JSON response changed");
            };
            // Warm JSON serialization before measuring retained heap with an empty cache.
            load(http, 1, 5, sf);
            cache.clear();
            out.put("empty_cache_memory", memory());
            Class<?> type = Class.forName("org.springframework.samples.petclinic.vet.VetRepository");
            Object repo = app.getBean(type);
            java.lang.reflect.Method paged = type.getMethod("findAll", Pageable.class);
            for (int p = 0; p < 1000; p++) paged.invoke(repo, PageRequest.of(p, 5));
            if (!(cache.getNativeCache() instanceof javax.cache.Cache<?, ?>)) CacheMigrationProbe.call(cache.getNativeCache(), "cleanUp");
            out.put("populated_cache_memory", memory());
            int retained;
            if (cache.getNativeCache() instanceof javax.cache.Cache<?, ?> jc) {
                retained = 0;
                for (Object entry : jc) retained++;
            } else {
                retained = ((Map<?, ?>)CacheMigrationProbe.call(cache.getNativeCache(), "asMap")).size();
            }
            require(retained == 1000, "Retained page count differs: " + retained);
            out.put("retained_probe_pages", retained);
            cache.clear();
            load(http, 1, 5, sf);
            out.put("hot", load(http, 1, 15, sf));
            require(((Number)((Map<?, ?>)out.get("hot")).get("sql")).longValue() == 0, "Hot workload executed SQL");
            cache.clear();
            Operation repository = page -> {
                org.springframework.data.domain.Page<?> value = (org.springframework.data.domain.Page<?>)paged.invoke(repo, PageRequest.of(page, 5));
                require(value.getTotalElements() == 10000 && value.getContent().size() == 5, "Repository page shape changed");
                for (int row = 0; row < 5; row++)
                    require(CacheMigrationProbe.call(value.getContent().get(row), "getLastName").equals(String.format("Study%05d", page * 5 + row)), "Repository page content changed");
            };
            load(repository, 2000, 5, sf);
            out.put("churn", load(repository, 2000, 15, sf));
            out.put("hot_unit", "HTTP JSON requests"); out.put("churn_unit", "repository page reads");
            out.put("http_json_sha256", HexFormat.of().formatHex(java.security.MessageDigest.getInstance("SHA-256").digest(expected)));
            out.put("http_json_bytes", expected.length);
            out.put("final_memory", memory());
            out.put("policy", CacheRuntimeProbe.policy(cache));
            out.put("manager", app.getBean(CacheManager.class).getClass().getName());
            out.put("dataset_rows", 10000); out.put("clients", 8);
            Files.writeString(Path.of(output), CacheRuntimeProbe.json(out) + "\n");
        }
        System.exit(0);
    }
}
