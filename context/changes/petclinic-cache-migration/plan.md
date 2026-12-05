# Porównawcza migracja cache Petclinic

## Cel i kontrakt

Na zgodę użytkownika kontynuować badanie po zmergowanym PR #35. W tym eksperymencie wybieramy **badawczy**, a nie organizacyjnie zatwierdzony kontrakt: expire-after-write 3600 s, maksimum 1000 wpisów, obiekty przez referencję, jawne czyszczenie całego cache po zmianie danych. Ten kontrakt zmienia oryginalną, nieograniczoną konfigurację Petclinic.

## Metoda

- Te same przypięte źródła Petclinic, trzy warianty: oryginał, Caffeine ze wspólną polityką, Ehcache/JCache ze wspólną polityką. Kod kontrolera, repozytorium i encji pozostaje identyczny. Zapisany patch zmienia tylko POM i konfigurację cache w kopii badawczej.
- Kontrole TTL 1 s i limitu 10 osobno dla obu silników. Odczytać rzeczywistą konfigurację, potwierdzić zachowanie referencji, null, pełnej listy i paginacji, SQL zimny/ciepły/po invalidacji oraz nieaktualność po zewnętrznym zapisie do DB do czasu jawnego czyszczenia.
- Pełny backend i rzeczywisty HTTP JSON. Ograniczony smoke współbieżności: 8 zimnych odczytów oraz 400 ciepłych żądań w 8 klientach. Rejestrować liczbę SQL i błędy oraz czas żądań; brak deklaracji wydajności produkcyjnej lub wygranej na podstawie pojedynczego lokalnego przebiegu.
- Zmierzyć rzeczywistą zmianę pakietów i JAR-ów, koszt patcha i utrzymania. Bez wymuszania identycznego classpath z oryginalnym BOM-em po jawnej migracji.
- Osobny raport i wyniki, bez nadpisywania historycznego badania runtime, PR do shape/shelfmark i CI.

## Progress

- [x] Odtwarzalny patch i trzy warianty.
- [x] Regresja funkcji i wspólny kontrakt.
- [x] Kontrole TTL/pojemności i smoke współbieżności.
- [x] Zmiana inwentarza, raport i ograniczenia.
- [x] Lokalna weryfikacja i materiały PR; bieżący status CI w PR.

## Rozszerzenie: regresja i powtarzane pomiary — 2026-12-03

Użytkownik wybrał dalszą ocenę Petclinic. Pozostaje ten sam badawczy kontrakt (TTL 1h, 1000 wpisów, referencje, jawne clear). Nie ma zatwierdzonego organizacyjnego SLA ani danych produkcyjnych; większy deterministyczny zbiór jest próbą syntetyczną.

- Uruchomić cały zestaw klas upstream H2, w tym HTTP, kontrolery, repozytoria, walidację, lokalizacje i współbieżny zapis. Osobno rozliczyć klasy wymagające MySQL/Postgres, bez ukrywania pominięć jako pełnego sukcesu.
- Porównać te same przypięte źródła i patch; nowy raport nie nadpisuje siedmiu historycznych scenariuszy.
- Cztery pary świeżych JVM, kolejność AB/BA/AB/BA, sekwencyjnie; identyczne limity 2 CPU / 1 GiB i JVM G1 / heap 256–512 MiB. Brak równoległego benchmarku.
- 10 000 syntetycznych weterynarzy bez specjalności, strony po 5. Osiem klientów: gorący odczyt pełnej listy przez rzeczywisty HTTP JSON oraz osobna presja bezpośrednio na paginowane repozytorium (2000 stron na 1000 wpisów). Rozgrzewka 5 s i pomiar 15 s na fazę. To lokalna próba obciążeniowa, nie reprezentatywny ruch organizacji ani długotrwały test stabilności.
- Rejestrować liczbę poprawnych odpowiedzi, p50/p95/p99, przepustowość, SQL, GC, CPU procesu, próbkowane heap/RSS i retained heap po GC przy pustym cache i 1000 rzeczywistych stronach repozytorium. Klient HTTP działa w tej samej JVM; pamięć całego procesu obejmuje jego koszt. Retained delta jest przybliżeniem, nie izolowanym rozmiarem struktur silnika.
- Przed odczytaniem wyników przyjąć badawcze progi: 0 błędów funkcjonalnych; mediana throughput Ehcache >=90% Caffeine i p95 <=110% w obu fazach; mediana peak RSS <=110%; wzrost mediany retained heap nie większy niż 16 MiB. Progi służą ocenie tego eksperymentu, nie są produkcyjnym SLO. Przedstawić też zakres wszystkich powtórzeń i wyniki par.
- Decyzja: niespełnienie progów przemawia przeciw migracji w tym kontrakcie; ich spełnienie dopuszcza kandydata, ale samo usunięcie jednego JAR-a nie uzasadnia migracji bez wykazanej korzyści utrzymaniowej. Bez organizacji nie zatwierdzamy wdrożenia.

### Progress rozszerzenia

- [x] Metoda, zakres, progi i odtwarzalne narzędzia przygotowane.
- [x] Regresja upstream: 81 testów na silnik (H2 77, PostgreSQL 2, MySQL 2), bez błędów/pominięć; osobny test izolacji i zamykania managerów.
- [x] Cztery pary pomiarów i kontrola źródeł/runtime; 6094 odpowiedzi HTTP i 157 674 odczyty repozytorium, bez błędów.
- [x] [Raport](evaluation.md), [wyniki](evaluation-results.json), [poprawiony patch](evaluation.patch) i aktualizacja roadmapy. Progi lokalne spełnione; brak samodzielnego uzasadnienia migracji i brak oceny potrzeby cache w rzeczywistym pilocie.

### Korekta metody po przebiegu diagnostycznym

Pierwszy wariant obciążenia HTML generował 2000 linków paginacji w każdej odpowiedzi i wykonywał jedynie kilkanaście żądań w fazie. Nie wytworzył zamierzonej presji na cache, więc jego wyniki wykluczono. Końcowy przebieg oddziela HTTP JSON pełnej listy (walidacja identycznych bajtów) od operacji na tym samym repozytorium używanym przez kontroler (walidacja pięciu nazw i liczby rekordów każdej strony). Jednostki throughput są osobne: żądania HTTP/s i odczyty repozytorium/s. Progi i polityka cache pozostają bez zmian.

Regresja pierwotnego patcha wykazała 4 błędy Ehcache przy współdzielonym domyślnym managerze JCache; Caffeine przeszedł 77 testów. Kandydat oceny używa osobnego providera/managera na kontekst z jawnym `destroyMethod="close"`. Historyczny patch i wyniki pozostają bez zmian; dowód regresji w `regression-before-fix.json`.
