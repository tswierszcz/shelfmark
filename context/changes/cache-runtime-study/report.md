# Cache w uruchomionych aplikacjach

Data: 2026-12-01. Kontynuacja [badania aplikacji Maven](../maven-application-study/report.md).

## Wynik

Uruchomiono oba niezmienione backendy na przypiętych źródłach. **Petclinic rzeczywiście używa Caffeine**, mimo obecności customizera JCache w kodzie. **JHipster używa Ehcache przez JCache**, również jako cache L2 Hibernate. Obie implementacje działają, ale ich domyślne kontrakty różnią się czasem życia, limitem pojemności i integracją ORM. Samo współdzielenie kategorii „local cache” nie uzasadnia wymiany bibliotek.

| Pomiar | Petclinic, konfiguracja domyślna | JHipster, prod |
| --- | --- | --- |
| Spring manager | CaffeineCacheManager | JCacheCacheManager |
| Natywny cache | Caffeine UnboundedLocalManualCache | Eh107Cache / EhcacheCachingProvider |
| TTL | brak skonfigurowanego expiry | 1 godzina, TimeToLiveExpiryPolicy |
| Limit rozmiaru | brak skonfigurowanej polityki eviction | 1000 wpisów na cache w heap |
| Hibernate L2 | wyłączony | włączony, ten sam manager JCache co Spring |
| Hibernate query cache | wyłączony | wyłączony |
| HTTP health | 200 | 200 |

To pomiary backendów na Maven runtime classpath, nie wdrożenia produkcyjnego ani gotowych executable JAR-ów. Petclinic działa na lokalnej H2; JHipster na nowym Postgres 16.15 z rzeczywistym schematem Liquibase i profilem prod. Źródła to te same pełne SHA z [manifestu](../../../tools/application-portfolio/manifest.json): Petclinic `6b2ad3e46f086bcafdb102314a605e837f582e1e`, JHipster `6f961d00ba3591f02cdf6d2b523c7aec86470171`.

## Co sprawdzono podczas działania

1. **Cache aplikacyjny:** wywołano prawdziwe proxowane repozytoria: `VetRepository.findAll()` oraz `UserRepository.findOneWithAuthoritiesByLogin("admin")`, używając danych upstream. Pierwszy odczyt wykonał po jednym zapytaniu Hibernate (Petclinic: 2 instrukcje SQL, JHipster: 1). Drugi wykonał **0 zapytań i 0 SQL**. Po wyczyszczeniu odpowiedniego cache ponownie wykonano zapytanie. To potwierdza działanie cache; nie jest benchmarkiem czasu odpowiedzi.
2. **Hibernate L2 w JHipsterze:** utworzono lokalny BankAccount, usunięto jego region z cache i odczytano encję w dwóch różnych EntityManagerach. Pierwszy odczyt dał miss i 1 SQL, drugi hit bez dodatkowego SQL. Po aktualizacji przez ORM kolejny odczyt widział nową wartość. Potwierdzono tożsamość obiektu managera przekazanego do Hibernate i używanego przez Spring. Ten test dotyczy jednej instancji, bez zewnętrznych zapisów SQL i bez konkurencji między węzłami.
3. **Kontrolowany TTL:** osobne uruchomienie JHipstera z TTL 1 sekundy i limitem 10. Wpis istniał od razu po zapisie i nie istniał po 1,5 sekundy. Natywna konfiguracja wskazała `PT1S`. Nie czekano godziny i nie przedstawiono krótkiego TTL jako domyślnej konfiguracji upstream.
4. **Kontrolowana pojemność:** osobne uruchomienie z limitem 10, przy zachowanym TTL 1 godziny. Po 200 zapisach pozostało **10 wpisów**. Oddziela to usuwanie z powodu pojemności od krótkiego TTL. Nie identyfikuje konkretnego algorytmu eviction ani zachowania pod obciążeniem produkcyjnym.

Wyniki wszystkich czterech scenariuszy: **PASS**. Pomiary i hashe plików: [results.json](results.json).

## Dlaczego deklaracje nie wystarczyły

Petclinic ma [customizer przeznaczony dla JCache](https://github.com/spring-projects/spring-petclinic/blob/6b2ad3e46f086bcafdb102314a605e837f582e1e/src/main/java/org/springframework/samples/petclinic/system/CacheConfiguration.java#L19-L50), ale podczas działania cache `vets` obsługuje CaffeineCacheManager, a w kontekście nie ma beanów managera JCache. Odczyt natywnych polityk nie wykazał expiry ani limitu. Nie należy przypisywać tej konfiguracji gwarancji TTL ani limitu 1000 znanych z drugiej aplikacji.

JHipster używa [builderów Ehcache, JCache i integracji Hibernate](https://github.com/jhipster/jhipster-sample-app/blob/6f961d00ba3591f02cdf6d2b523c7aec86470171/src/main/java/io/github/jhipster/sample/config/CacheConfiguration.java#L24-L59). Natywny odczyt potwierdził konfigurację z profilu prod. Zastąpienie Ehcache samym Caffeine core nie zachowuje kontraktu JCache ani tej konfiguracji ORM; wymagałoby odpowiedniego providera, zmian konfiguracji i testów.

Wykryto też różnicę między inwentarzem a runtime: **Petclinic ma 107 JAR-ów i classpath zgodny z BOM-em; JHipster ma 130 JAR-ów wobec 134 komponentów w BOM-ie.** Cztery brakujące artefakty to `jaxb-runtime`, `jaxb-core`, `txw2` 4.0.5 oraz `istack-commons-runtime` 4.1.2. Maven dependency tree wskazuje dla całej tej gałęzi **provided**; POM jawnie deklaruje `jaxb-runtime` jako provided. Oryginalny generator CycloneDX zapisał je w BOM-ie jako required, mimo wyłączenia includeProvidedScope. Zapisano oba dowody i nie dokładano artefaktów do runtime tylko po to, aby wyrównać liczby. Nie ustalono tutaj przyczyny wewnątrz generatora.

To nie podważa poprzedniego pomiaru, że DT/Shelfmark wiernie przeniosły deklaracje z BOM-u. Pokazuje jego granicę: **zgodność z wejściem SBOM nie dowodzi zgodności z runtime**. Poprzednie BOM-y i historyczne wyniki pozostają niezmienione.

## Odtwarzanie i walidacja

```sh
python3 tools/application-portfolio/cache_runtime.py
```

Wymagania i opcja ponownego użycia archiwów: [README](../../../tools/application-portfolio/README.md#runtime-cache-follow-up). Narzędzie pobiera przypięte archiwa i sprawdza ich SHA-256, kompiluje backendy bez edycji źródeł, zapisuje hashe POM-ów, plików Java/resources oraz wszystkich rzeczywistych JAR-ów. Maven/JDK 17 uruchamia się w obrazie o zapisanym digest; użyte wersje pluginów i komendy są w wynikach. Pełny JDK jest potrzebny, ponieważ lokalny JRE nie zapewnia kompilacji dla deklarowanej Java 17.

Zewnętrzny launcher uruchamia pełny SpringApplication i embedded HTTP na loopback z losowym portem. Nie zastępuje beanów aplikacji. Omija wrapper `main` upstream; aktywny profil JHipster prod jest podany jawnie. Włączono statystyki Hibernate oraz health, wyłączono restart devtools na poziomie JVM i automatyczne Docker Compose. Pominięto budowę zasobów przeglądarki i upstream lifecycle testów. To jawne różnice względem zwykłego uruchomienia deweloperskiego.

Źródła Java/resources i POM-y zachowały identyczne hashe po kompilacji i wszystkich scenariuszach. Kontenery Maven/JVM oraz tymczasowego Postgresa posprzątano; końcowe `docker ps` nie wykazało kontenerów badania. Prywatne logi i klasy pozostają w katalogu `/tmp/shelfmark-cache-runtime-*`.

Backend Shelfmark: `go vet ./...` i `go test ./...` PASS (testy z cache Go). Web: typecheck, 100 testów i build PASS. Kod produktu Shelfmark nie był zmieniany. Główną walidacją tego wycinka są kompilacje obu backendów i cztery rzeczywiste scenariusze, nie testy odtwarzające strukturę narzędzia.

## Ocena migracji

**0 zaakceptowanych migracji i brak wyliczenia oszczędności.** Cache jest potwierdzonym wspólnym zastosowaniem, lecz zachowania nie są identyczne. Kopiowanie TTL 1 godziny i limitu 1000 do Petclinic zmieniałoby jego obecną semantykę. W JHipsterze trzeba zachować obsługę JCache, regionów Hibernate, aktualizacji ORM oraz granic pamięci i wygaśnięcia.

Następny mały eksperyment może porównać migrację Petclinic na wspólny provider, ale musi najpierw jawnie określić oczekiwany TTL, limit i dopuszczalną nieaktualność danych. Niezbędne pozostają testy regresji, obciążenia i współbieżności oraz koszt utrzymania. Ten etap potwierdził stan wyjściowy i wymagania; nie zamienia ich w zgodę na produkcyjną konsolidację.
