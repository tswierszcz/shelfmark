# Porównawcza migracja cache Petclinic

Data: 2026-12-01. Kontynuacja [badania runtime](../cache-runtime-study/report.md), po merge PR #35.

## Wynik

**Migracja Petclinic z Caffeine na Ehcache/JCache jest technicznie wykonalna w sprawdzonym zakresie.** Siedem rzeczywistych scenariuszy przeszło. Warianty ze wspólną polityką zwracają te same dane i odpowiedzi HTTP, zachowują cache listy i paginacji, przechowywanie przez referencję, obsługę null oraz jawne odświeżanie po zmianie danych. TTL i limit pojemności działają w obu silnikach.

Wybraliśmy jawnie **badawczy kontrakt**: expire-after-write 3600 s, maksymalnie 1000 wpisów w cache `vets`, obiekty przez referencję, invalidacja przez wyczyszczenie całego cache. To zmienia oryginalną, nieograniczoną konfigurację Petclinic. Nie jest zatwierdzonym standardem rzeczywistej organizacji ani zgodą na wdrożenie. Liczba zaakceptowanych migracji pozostaje 0; mamy jeden technicznie sprawdzony wariant eksperymentalny.

## Porównanie

| Wariant | TTL / limit | Runtime JAR-y | Ciepłe HTTP | Zimne żądania równoległe |
| --- | --- | ---: | --- | --- |
| Oryginał Caffeine | bez skonfigurowanych limitów | 107 | 400, 0 błędów, 0 SQL | 8 żądań, 2 zapytania / 4 SQL |
| Caffeine ze wspólną polityką | 1h / 1000 | 107 | 400, 0 błędów, 0 SQL | 8 żądań, 2 zapytania / 4 SQL |
| Ehcache/JCache ze wspólną polityką | 1h / 1000 | 106 | 400, 0 błędów, 0 SQL | 8 żądań, 2 zapytania / 4 SQL |

Trzy warianty dały identyczny SHA-256 JSON z rzeczywistego endpointu `/vets`. Sprawdzono wszystkich sześciu weterynarzy z danych upstream, trzy strony po dwa elementy, ich zgodność z pełną listą oraz ciepłe odczyty bez SQL. Referencje kolekcji i stron są zachowane. Hibernate L2 pozostał wyłączony, zgodnie ze stanem wyjściowym Petclinic.

Zewnętrzna zmiana imienia w lokalnej H2 nie odświeżała automatycznie istniejącego wpisu. Dopiero jawne `cache.clear()` przywracało zapytanie i widoczną nową wartość. Po kontroli przywrócono dane. To potwierdza potrzebę uzgodnienia nieaktualności danych i invalidacji; nie dowodzi spójności przy wielu węzłach lub równoczesnych zapisach.

Oddzielne kontrole dla obu silników:

- **TTL 1 s:** po 1,5 s repozytorium ponownie wykonało zapytanie i zwróciło te same dane. Nie czekano godziny; skrócony TTL nie jest konfiguracją bazową.
- **Limit 10, TTL 1h:** po 200 zapisach pozostało 10 wpisów w każdym wariancie. Dla Caffeine jawnie wywołano natywne `cleanUp()`, by dokończyć maintenance. To potwierdza limit po ustabilizowaniu, nie identyczny algorytm ani natychmiastowość eviction pod obciążeniem.

## Koszt i korzyść konsolidacji

[Patch](migration.patch) zmienia tylko dwa pliki kopii źródeł: POM i konfigurację cache. Kontroler, repozytorium, encje i pozostałe zasoby zachowują hashe upstream.

- Caffeine 3.3.1 usuwa się z POM/runtime; znika też przechodni `error_prone_annotations` 2.50.0. Dochodzi Ehcache 3.10.8 z klasyfikatorem `jakarta`. Wynik netto: **107 → 106 JAR-ów** w tym runtime classpath. Nie oznacza to automatycznie mniejszego rozmiaru binarnego, zużycia pamięci lub kosztu bezpieczeństwa.
- API JCache już występowało w Petclinic. Kandydat rzeczywiście używa JCacheCacheManager i `storeByValue=false`; test referencji potwierdza brak niezamierzonego kopiowania obiektów. Owijanie natywnej konfiguracji przez Eh107Configuration opisuje [dokumentacja providera](https://www.ehcache.org/documentation/3.10/107.html).
- Ehcache ma dokładnie ten sam artefakt i SHA-256 co w badanym JHipsterze. W tej parze aplikacji liczba silników lokalnego cache zmienia się z **2 na 1**. To redukcja różnorodności bibliotek w próbce, nie połączenie danych lub managerów działających w osobnych aplikacjach.
- Pojawia się koszt: konfiguracja używa builderów Ehcache, a jego zależność musi być dostępna przy kompilacji. Oryginalny Caffeine był zależnością runtime. Wariant kontrolny Caffeine osiąga ten sam TTL i limit jednym ustawieniem `spring.cache.caffeine.spec`; sam cel ograniczenia pamięci/TTL nie wymaga wymiany silnika.

Jest więc techniczny argument za wspólnym providerem, jeśli organizacja chce go utrzymywać. Ten eksperyment nie wylicza ROI, czasu pracy migracji ani oszczędności finansowych.

## Współbieżność i czasy

Każdy z trzech wariantów wykonał 400 ciepłych żądań HTTP w 8 klientach, po wcześniejszych 8 zimnych żądaniach. Wszystkie odpowiedzi miały status 200 i identyczną treść. Dwa zapytania podczas zimnego startu pokazują, że nie ma tutaj gwarancji pojedynczego ładowania cache; wynik konkretnego przebiegu nie określa maksymalnego stampede.

Lokalne p50/p95 klienta: oryginał 8,90/13,47 ms, Caffeine ze wspólną polityką 8,82/12,44 ms, Ehcache 8,29/12,45 ms. To **pojedynczy ograniczony smoke test**, z narzutem HTTP, JIT i współdzielonym hostem. Nie powtarzano kontrolowanego benchmarku w losowej kolejności, nie mierzono stabilności długiego obciążenia, pamięci ani produkcyjnego SLO. Nie ogłaszamy wygranej wydajnościowej żadnego silnika.

## Odtworzenie

```sh
python3 tools/application-portfolio/cache_migration.py
# Można ponownie użyć archiwum; SHA-256 nadal podlega weryfikacji:
python3 tools/application-portfolio/cache_migration.py --archives /absolute/path/to/collection
```

Wymagania: Python i Docker z dostępem do Maven/GitHub. Narzędzie używa tego samego przypiętego SHA Petclinic oraz przypiętego digest obrazu Maven/JDK 17. Oryginalne archiwum jest weryfikowane, patch powstaje deterministycznie, a hashe źródeł i wszystkich JAR-ów trafiają do [wyników](results.json). Caffeine z polityką używa tych samych klas co oryginał i jedynie innych parametrów startu. Po kompilacji i scenariuszach ponownie sprawdza się, że poza jawnym patchem źródła się nie zmieniły. Historyczne BOM-y i wcześniejsze wyniki pozostają osobnymi pomiarami.

Zewnętrzny launcher uruchamia pełny backend Spring, H2 i HTTP na loopback z losowym portem. Pomija wrapper main upstream oraz budowę zasobów przeglądarki, włącza statystyki Hibernate i wyłącza restart devtools / Docker Compose. Nie testuje gotowego executable JAR-a ani pełnego upstream zestawu testów. Kontenery wszystkich uruchomień zostały posprzątane, również obsługa błędu/timeout wykonuje cleanup.

Lokalna walidacja Shelfmark: go vet i go test PASS (testy z cache Go); web typecheck, 100 testów i build PASS. Główny odbiór tego wycinka stanowią kompilacje obu backendów i siedem rzeczywistych scenariuszy.

## Dalsza decyzja

Wariant nadaje się do dalszej oceny jako kandydat migracji. Przed produkcyjną decyzją potrzebne są: zaakceptowany kontrakt świeżości/invalidacji, pełna regresja aplikacji, obciążenie i pamięć na reprezentatywnych danych oraz koszt utrzymania wspólnego providera. Jeśli celem jest wyłącznie TTL i limit, wariant pozostawiający Caffeine już spełnia sprawdzone wymagania.
