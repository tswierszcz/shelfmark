import java.nio.file.*;
import java.util.*;
import org.springframework.boot.SpringApplication;
import org.springframework.cache.Cache;
import org.springframework.cache.CacheManager;
import org.springframework.context.ConfigurableApplicationContext;

/** Regression for ownership, isolation and close of experimental JCache managers. */
public class CacheLifecycleProbe {
    public static void main(String[] args) throws Exception {
        Class<?> application = Class.forName("org.springframework.samples.petclinic.PetClinicApplication");
        String[] options = Arrays.copyOfRange(args, 1, args.length);
        javax.cache.CacheManager firstNative, secondNative;
        try (ConfigurableApplicationContext first = SpringApplication.run(application, options)) {
            Cache a = Objects.requireNonNull(first.getBean(CacheManager.class).getCache("vets"));
            firstNative = first.getBean(javax.cache.CacheManager.class);
            Object marker = new Object();
            a.put("lifecycle-probe", marker);
            try (ConfigurableApplicationContext second = SpringApplication.run(application, options)) {
                Cache b = Objects.requireNonNull(second.getBean(CacheManager.class).getCache("vets"));
                secondNative = second.getBean(javax.cache.CacheManager.class);
                CacheMigrationProbe.require(firstNative != secondNative, "Contexts share a JCache manager");
                CacheMigrationProbe.require(b.get("lifecycle-probe") == null, "Cache content leaked between contexts");
                b.put("lifecycle-probe", marker);
                first.close();
                CacheMigrationProbe.require(firstNative.isClosed(), "First manager was not closed with its context");
                CacheMigrationProbe.require(!secondNative.isClosed() && b.get("lifecycle-probe").get() == marker,
                                            "Closing one context invalidated the other");
            }
            CacheMigrationProbe.require(secondNative.isClosed(), "Second manager was not closed with its context");
        }
        Files.writeString(Path.of(args[0]), "{\"result\":\"pass\",\"independent_managers\":true,\"isolated_entries\":true,\"close_owned_manager\":true,\"other_context_survives_close\":true}\n");
        System.exit(0);
    }
}
