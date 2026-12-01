# Ocena wskazań na aplikacjach Maven

Data: 2026-12-01. Badanie źródeł publicznych, bez rzeczywistej organizacji.

## Wynik

Shelfmark poprawnie przeniósł **260 wpisów** z trzech rzeczywistych BOM-ów przez DT 5.2.2 i rozdzielił **5 grup różnych pakietów** od **6 grup dryftu wersji**. Sprawdzenie kodu nie uzasadniło żadnej gotowej migracji. Cache jest konkretnym tematem do dalszego porównania; profile baz, wspólna rodzina Spring MVC i szeroka etykieta utilities wyjaśniają trzy mylące interpretacje. Logging wymaga danych o uruchomionej aplikacji. Dwa dodatkowe przykłady pokazują współpracujące moduły, których nie należy traktować jako zamienników.

## Materiał i pokrycie

| Aplikacja | Przypięty wybór źródeł | Wpisy | Bezpośrednie | Zaklasyfikowane |
| --- | --- | ---: | ---: | ---: |
| Spring Petclinic | snapshot main z 2026-12-01, SHA 6b2ad3e… | 107 | 16 | 30 |
| JHipster Sample App | v8.11.0, SHA 6f961d0…, Maven prod | 134 | 32 | 47 |
| Checkstyle CLI | checkstyle-14.4.0, SHA 7d9e948… | 19 | 9 | 10 |
| Razem | pełne SHA i hashe w manifeście | 260 | 57 | 87 |

To aplikacje webowe i rzeczywisty CLI, choć Checkstyle udostępnia też API biblioteczne. Dwie próbki używają Spring; próbka nie reprezentuje wszystkich organizacji. Petclinic jest jawnie snapshotem, nie wydaniem stabilnym. Wybrany profil Maven JHipstera nie dowodzi aktywnego profilu wdrożenia. Inwentarz dotyczy Maven/JVM, bez zależności npm i obrazu systemu.

260 wpisów projektowych odpowiada 250 rekordom bibliotek z wersją/wariantem oraz **187 pakietom** po normalizacji tożsamości. Katalog badawczy opisuje **63 pakiety i 55 głównych możliwości**: wszystkie 50 różnych pakietów bezpośrednich, czyli 57 wystąpień. Łącznie zaklasyfikowane są 87/260 wpisów (33,5%) i 63/187 pakietów (33,7%). **124 pakiety / 173 wpisy pozostają bez klasyfikacji.** To jawna granica badania, szczególnie dla przechodnich silników logowania i Jackson 3. Brak wskazania nie jest potwierdzeniem braku nakładania się funkcji.

Klasyfikacje przygotowano dla tej próbki, wykorzystując deklaracje przypiętych POM-ów i dokumentację upstream. Szczegółowo sprawdzono zastosowania wymienione niżej; nie wykonano przeglądu wszystkich API ani niezależnego pomiaru trafności automatycznego klasyfikatora. Katalog jest osobną, lokalnie podpisaną publikacją badawczą; produkcyjny seed pozostaje bez zmian.

## Wskazania sprawdzone w źródłach

| Grupa | Co pokazuje kod/config | Ocena |
| --- | --- | --- |
| Caffeine / Ehcache | [Petclinic używa adnotacji cache](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/java/org/springframework/samples/petclinic/vet/VetRepository.java#L37-L56); [POM deklaruje Caffeine core i API JCache](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/pom.xml#L66-L84). [JHipster konfiguruje Ehcache, TTL, heap oraz Hibernate](https://github.com/jhipster/jhipster-sample-app/blob/6f961d00ba3591f02cdf6d2b523c7aec86470171/src/main/java/io/github/jhipster/sample/config/CacheConfiguration.java#L24-L59). | Uzasadniony temat do zbadania standardu. Caffeine core nie jest modułem JCache; [customizer JCache](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/java/org/springframework/samples/petclinic/system/CacheConfiguration.java#L19-L50) nie dowodzi wyboru aktywnego providera. Potrzebne uruchomienie i testy semantyki, spójności oraz obciążenia. |
| H2 / MySQL / PostgreSQL | Wszystkie trzy są w BOM-ie Petclinic jako required, ale [upstream wybiera bazę profilem](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/README.md#L64-L68): [domyślnie H2](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/resources/application.properties#L1-L4), [MySQL](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/resources/application-mysql.properties#L1-L7), [PostgreSQL](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/resources/application-postgres.properties#L1-L7). | Mylący wniosek o zbędnych sterownikach. Wspierane konfiguracje są alternatywne. Required nie dowodzi równoczesnego użycia; usunięcie ograniczałoby wspierane backendy. |
| starter-webmvc / starter-web | [Kontroler Petclinic](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/java/org/springframework/samples/petclinic/owner/OwnerController.java#L25-L77) i [REST JHipstera](https://github.com/jhipster/jhipster-sample-app/blob/6f961d00ba3591f02cdf6d2b523c7aec86470171/src/main/java/io/github/jhipster/sample/web/rest/BankAccountResource.java#L20-L50) używają Spring MVC. POM-y wskazują różne główne linie Boot: 4.2.0 i 3.4.5. | Wspólna rodzina frameworka, różne artefakty bootstrapu; brak dowodu na dwa niezależne silniki wymagające konsolidacji. Ewentualne wyrównanie Boot wymaga osobnego badania upgrade. |
| Guava / Commons Lang | [Checkstyle wyszukuje klasy przez Guava ClassPath](https://github.com/checkstyle/checkstyle/blob/7d9e9489b58531edd4447503f694a5bd4f475209/src/main/java/com/puppycrawl/tools/checkstyle/utils/ModuleReflectionUtil.java#L54-L64), a [JHipster normalizuje login przez Commons Lang](https://github.com/jhipster/jhipster-sample-app/blob/6f961d00ba3591f02cdf6d2b523c7aec86470171/src/main/java/io/github/jhipster/sample/domain/User.java#L103-L112). | Szeroka kategoria utilities daje mylącą sugestię zamienności. Zaobserwowane użycia są różne; potrzebne pełne mapowanie API i koszt zmian. |
| Commons Logging / SLF4J | [Checkstyle deklaruje oba API oraz slf4j-simple](https://github.com/checkstyle/checkstyle/blob/7d9e9489b58531edd4447503f694a5bd4f475209/pom.xml#L344-L471); [Main używa Commons Logging](https://github.com/checkstyle/checkstyle/blob/7d9e9489b58531edd4447503f694a5bd4f475209/src/main/java/com/puppycrawl/tools/checkstyle/Main.java#L39-L79). | Brak danych o aktywnym routingu/providerach. API i provider mogą współpracować. Nie dowiedziono podwójnego logowania ani nieużywanego API. |
| Kontrola: moduły JSON | [JavaTime i Hibernate są osobnymi beanami Jacksona](https://github.com/jhipster/jhipster-sample-app/blob/6f961d00ba3591f02cdf6d2b523c7aec86470171/src/main/java/io/github/jhipster/sample/config/JacksonConfiguration.java#L18-L48), obsługującymi różne typy. | Uzasadnione współistnienie. Oddzielne kategorie zapobiegają sztucznej grupie zamienników. Ten dowód nie rozstrzyga użycia HPPC/JAXB. |
| Kontrola: parsowanie | [ANTLR parsuje gramatykę Javy](https://github.com/checkstyle/checkstyle/blob/7d9e9489b58531edd4447503f694a5bd4f475209/src/main/java/com/puppycrawl/tools/checkstyle/JavaParser.java#L29-L50); [Saxon wykonuje XPath nad drzewem](https://github.com/checkstyle/checkstyle/blob/7d9e9489b58531edd4447503f694a5bd4f475209/src/main/java/com/puppycrawl/tools/checkstyle/utils/XpathUtil.java#L39-L50); [Picocli obsługuje CLI](https://github.com/checkstyle/checkstyle/blob/7d9e9489b58531edd4447503f694a5bd4f475209/src/main/java/com/puppycrawl/tools/checkstyle/Main.java#L109-L120). | Współpracujące etapy, odrębne możliwości. Wspólne słowo „parser” nie uzasadnia wymiany bibliotek. |

Pełne werdykty, potrzebne dalsze dowody oraz 20 odnośników z numerami linii i SHA-256 plików: [review.json](../../../tools/application-portfolio/review.json). Nie uruchamialiśmy badanych aplikacji; źródła i deklarowana konfiguracja nie zastępują danych runtime.

## Wersje i próbna polityka

Sześć grup dryftu to PostgreSQL oraz pięć starterów Boot: actuator, cache, data-jpa, thymeleaf, validation. Startery mają wersje 3.4.5 / 4.2.0; PostgreSQL 42.7.5 / 42.7.14. Pięć starterów opisuje różnicę stosu frameworka, nie pięć niezależnych oszczędności. Dashboard pokazuje pięć z sześciu grup; pełne mapowanie wersja → projekt jest w `direct_version_drift` wyników. Wszystkie pięć grup różnych pakietów mieści się na liście hotspotów i zgadza z pełnymi raportami projektów.

Przed standardem: **0 flag kandydatów**. Jawnie kontrfaktyczne standardy PostgreSQL i Ehcache dały **3 flagi**, wszystkie w Petclinic: H2, MySQL, Caffeine. Wszystkie miały scope required, więc sama ta etykieta nie eliminuje mylącej interpretacji. Standardy istnieją wyłącznie w bazie tego eksperymentu. **0 zaakceptowanych migracji, brak wyliczenia oszczędności.**

## Weryfikacja i odtworzenie

```sh
python3 tools/application-portfolio/generate.py
python3 tools/application-portfolio/run.py
```

Szczegóły wymagań i ograniczeń: [README](../../../tools/application-portfolio/README.md).

- Oryginalne BOM-y: compile/runtime, bez test/provided/system, bez zmieniania grafów lub dokładania zależności. Checkstyle wymaga wyłączenia flagi pomijającej BOM dla modułów z wyłączonym deploy; nie wykonano wdrożenia ani cyklu kompilacji upstream.
- Dwa kompletne generowania w tym samym środowisku/cache dały identyczne archiwa, BOM-y i manifesty; [zapis porównania](reproducibility.json). Stały timestamp dotyczy metadanych generatora. Nie gwarantuje to powtarzalności przy innych toolchainach lub zmienionych artefaktach zdalnych.
- Rzeczywisty DT 5.2.2 → Shelfmark: identyczne pełne PURL-e, grafowe role 16/32/9 direct i wszystkie **260 scope**. Petclinic: 106 required + 1 optional; JHipster: 134 required; Checkstyle: 19 required. Dwa warianty XML Resolver z tym samym pakietem/wersją są osobnymi wpisami, dzięki zachowaniu classifier w audycie.
- Staging katalogu nie zmienił raportów, aktywacja sklasyfikowała przygotowany podzbiór. Ponowny import, restart i import przy wyłączonym katalogu zachowały pomiary i próbną politykę. Sprawdzono brak wygenerowanych sekretów w logach usług. Bootstrap tworzy też techniczne projekty kontraktowe w DT; nie należą do trzech projektów badania.
- Backend: `go vet ./...`, `go test ./...` — PASS (wyniki testów z cache Go). Web: typecheck, 100 testów, build — PASS. Build wymagał lokalnego portu do prerenderu i przeszedł poza sandboxem. Nie zmieniano kodu produktu; główną walidacją zmiany jest rzeczywiste badanie oraz powtórne generowanie danych.

Surowe pomiary: [results.json](results.json); pochodzenie danych: [manifest.json](../../../tools/application-portfolio/manifest.json). Identyfikatory UUID w pomiarach należą do usuniętych zasobów lokalnych, nie są linkami do istniejących wdrożeń. Procesy i kontenery badania zostały posprzątane.

## Następny krok

Najlepiej uzasadniony dalszy wycinek to uruchomienie obu aplikacji webowych i sprawdzenie rzeczywistego wyboru cache managera, konfiguracji TTL/eviction oraz integracji z Hibernate. Dopiero po tym można przygotować małą migrację porównawczą z testami. Poszerzenie katalogu zależności przechodnich jest odrębnym zadaniem. Odbiór rzeczywistej organizacji, migracja jej bazy oraz decyzje właścicieli aplikacji pozostają otwarte w M-2.
