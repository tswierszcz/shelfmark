# Rozszerzona ocena cache Petclinic

Badanie rozpoczęte 2026-12-03. Kontynuacja [pierwszego eksperymentu](report.md); jego patch i siedem historycznych scenariuszy pozostają bez zmian.

## Decyzja

**Pozostawić Caffeine w badanej aplikacji, dopóki rzeczywisty standard organizacji nie uzasadni ujednolicenia silników.** Poprawiony kandydat Ehcache spełnia przyjęte lokalne progi funkcjonalne, wydajności i pamięci. Wyniki nie uzasadniają samodzielnie kosztu migracji. Liczba zatwierdzonych migracji pozostaje 0.

Zysk techniczny to możliwość utrzymywania jednego providera w badanej parze Petclinic/JHipster. W Petclinic liczba runtime JAR-ów spada 107 → 106, natomiast ich łączny rozmiar rośnie 63,31 → 63,98 MiB (+703 084 bajty). Kandydat wymaga konfiguracji zależnej od Ehcache oraz jawnego zarządzania cyklem życia managera. Wariant Caffeine ze wspólną polityką wymaga tylko ustawienia konfiguracji.

## Czy cache jest w ogóle potrzebny?

Cache `vets` jest istniejącą częścią przykładowego Petclinic. Przechowuje wyniki pobrania listy weterynarzy i stron tej listy, aby powtarzane odczyty nie wykonywały SQL. Badanie dotyczy zamiany tego silnika; nie dodaje cache do Shelfmark.

**Nie ustaliliśmy, że baza rzeczywistego pilota wymaga cache.** Nie ma pomiaru ruchu organizacji, jej SLO ani wariantu bez cache. Wszystkie pomiary obciążenia wykonano lokalnie, na tymczasowej H2 i danych syntetycznych. Testy zewnętrznych baz używają osobnych, tymczasowych kontenerów. Nie wysyłano tego ruchu do produkcji Shelfmark ani DT organizacji.

Przed decyzją w realnej aplikacji należy najpierw sprawdzić częstotliwość odczytów, koszt SQL, wymaganą świeżość i zachowanie bez cache. Mały ruch i tanie zapytania mogą nie uzasadniać tej optymalizacji. Wspólna kategoria funkcjonalna w Shelfmark jest początkiem przeglądu, nie dowodem konieczności migracji ani utrzymywania cache.

## Regresja i wykryta wada kandydata

Pierwotny patch przeszedł krótki smoke, lecz szersza regresja wykazała **4 błędy z 77 testów H2**. Caffeine przeszedł wszystkie 77. Różne konteksty Spring w jednej JVM korzystały z domyślnego managera providera JCache; ponowne utworzenie `vets` kończyło się `A Cache named [vets] already exists`. [Zapis przed poprawką](regression-before-fix.json) wiąże wynik z SHA-256 historycznego patcha.

[Nowy patch](evaluation.patch) tworzy provider/manager należący do konkretnego kontekstu i deklaruje `destroyMethod="close"`. Nie współdzieli istniejącego cache między aplikacjami. Zmienia tylko POM i konfigurację cache w kopii badawczej; kontroler, repozytorium i encje pozostają upstream.

Po poprawce oba warianty przeszły po **77 testów H2**, bez pominięć. Zakres obejmuje istniejące testy kontrolerów, walidacji, repozytoriów, lokalizacji, rzeczywistego HTTP i równoczesnego dodawania zwierzęcia. Osobny test dwóch jednoczesnych kontekstów potwierdził różne managery, izolację wpisów, zamknięcie własnego managera i działanie drugiego cache po zamknięciu pierwszej aplikacji.

Każdy wariant przeszedł dodatkowo po 2 niezmienione testy upstream na PostgreSQL 16 i po 2 na MySQL 26.10, bez pominięć. PostgreSQL uruchomiono w dedykowanym kontenerze zamiast Compose; MySQL korzystał z upstream Testcontainers. **Końcowa regresja: 81 testów na wariant, 162 łącznie, 0 błędów i 0 pominięć**, plus osobny sprawdzian izolacji i zamykania managerów. Identyfikatory obrazów baz znajdują się w wynikach.

## Metoda porównania

- Te same przypięte źródła i obraz Maven/JDK 17; hashe źródeł, observerów, JAR-ów i patcha zapisane w [wynikach](evaluation-results.json).
- Badawczy kontrakt: TTL po zapisie 3600 s, maksymalnie 1000 wpisów, referencje obiektów i jawne wyczyszczenie całego cache. To nie jest zatwierdzona polityka organizacji.
- Cztery pary świeżych JVM, sekwencyjnie w kolejności Caffeine/Ehcache, Ehcache/Caffeine, Caffeine/Ehcache, Ehcache/Caffeine. Każdy kontener: limit 2 CPU i 1 GiB; G1, heap 256–512 MiB. Host: Intel i7-1270P, Linux x86_64; CPU nie były dedykowane wyłącznie badaniu.
- 10 000 deterministycznych weterynarzy bez specjalności. Osiem klientów w pętli zamkniętej, 5 s rozgrzewki i 15 s pomiaru na fazę.
- **HTTP:** rzeczywisty `/vets`, JSON pełnej listy o rozmiarze 1 028 907 bajtów. Każda odpowiedź ma identyczne bajty i status 200; SHA-256 jest identyczny we wszystkich ośmiu uruchomieniach. Gorąca faza nie wykonuje SQL.
- **Presja:** bezpośrednie wywołania tego samego paginowanego repozytorium, z którego korzysta kontroler. Jednolity losowy wybór z 2000 stron po 5 rekordów, przy limicie 1000 wpisów. Każdy odczyt sprawdza pięć nazw i total 10 000; faza wykonuje ponad 10 000 operacji oraz SQL w każdym uruchomieniu. To operacje repozytorium, a nie żądania HTTP.

Pierwszy diagnostyczny wariant HTML wykluczono: Petclinic generował linki do wszystkich 2000 stron w każdej odpowiedzi, co zdominowało czas i nie wytworzyło potrzebnej presji na cache. Nie zmieniano szablonu aplikacji, by uzyskać korzystniejszy wynik. Zamiast tego rozdzielono JSON HTTP i odczyty repozytorium. Progi i polityka cache pozostały bez zmian.

## Wydajność

| Pomiar — mediana [min–max] | Caffeine | Ehcache |
| --- | ---: | ---: |
| HTTP JSON, żądania/s | 51.05 [47.76–53.58] | 49.72 [48.14–52.38] |
| HTTP JSON, p95 ms | 200.93 [200.16–206.33] | 205.47 [200.64–207.57] |
| HTTP JSON, p99 ms | 248.51 [208.62–289.00] | 288.67 [215.13–291.28] |
| Repozytorium, odczyty/s | 1277.70 [1180.95–1370.57] | 1342.51 [1301.02–1396.82] |
| Repozytorium, p95 ms | 78.03 [76.80–79.11] | 77.36 [76.93–77.76] |
| Repozytorium, p99 ms | 86.11 [85.11–87.02] | 86.12 [84.18–86.37] |

Łącznie: **6094 poprawne odpowiedzi HTTP i 157 674 poprawne odczyty repozytorium, 0 błędów** w mierzonych fazach. Rozgrzewki są poza tymi licznikami. Przepustowość faz ma różne jednostki; porównujemy silniki w obrębie tej samej fazy.

Mediana HTTP Ehcache jest o 2,6% niższa, a p95 o 2,3% wyższe. Mediana przepustowości repozytorium jest o 5,1% wyższa, a p95 o 0,9% niższe. Cztery pary nie dowodzą statystycznej równoważności ani ogólnej przewagi silnika. JSON i jego walidacja kosztują CPU; klient HTTP działa w tej samej JVM i korzysta z tego samego limitu CPU co aplikacja.

## Pamięć i progi

| Pomiar — MiB, mediana [min–max] | Caffeine | Ehcache |
| --- | ---: | ---: |
| Peak RSS, HTTP | 513.48 [503.51–620.81] | 544.17 [513.46–581.41] |
| Peak RSS, repozytorium | 516.38 [505.75–623.27] | 545.88 [516.09–583.95] |
| Delta retained heap przy 1000 stron | 0.66 [0.15–1.15] | 0.65 [0.16–1.16] |

Retained heap to różnica po trzech wywołaniach GC przy pustym cache i po zapisaniu dokładnie 1000 rzeczywistych stron repozytorium. GC jest poza fazami czasowymi. Mediany delta heap są niemal identyczne, a zakresy około 0,15–1,16 MiB pokazują istotny wpływ pozostałych efektów JVM. Nie wyliczamy z nich dokładnego rozmiaru wpisu ani oszczędności pamięci.

RSS dotyczy całego procesu, łącznie z H2 i klientem HTTP, i jest próbkowany co 100 ms. Mediany peak RSS Ehcache są wyższe o około 6% (HTTP) i 5,7% (repozytorium). W parach 3 i 4 iloraz RSS przekraczał 1,10, choć kryterium mediany spełniono. Rozrzut nie pozwala obiecać stabilnego ograniczenia narzutu RSS do 10% w każdym uruchomieniu.

Przed pomiarami przyjęto: 0 błędów, mediana throughput Ehcache >=90% Caffeine, p95 <=110% w obu fazach, mediana peak RSS <=110% i wzrost mediany retained heap <=16 MiB. **Wszystkie te progi zostały spełnione.** Są kryteriami tego lokalnego eksperymentu, bez produkcyjnego SLO i bez oszacowania ROI.

## Odtworzenie i granice wyniku

Procedura: [README narzędzi](../../../tools/application-portfolio/README.md#repeated-cache-evaluation-and-upstream-regression). Observery zapisują politykę cache i kontrolują referencje, null, strony, zimny/ciepły SQL i odświeżenie po jawnym clear, wykorzystując istniejącą regresję pierwotnego eksperymentu. Dane i kod źródłowy są sprawdzane przed/po wykonaniu; observer nie podmienia beanów aplikacji.

Uruchomiono istniejące testy backendu przez jawne cele resources/compiler/Surefire. Nie jest to pełny lifecycle Maven verify, test executable JAR-a, kompilacja native ani regresja zasobów przeglądarki. Krótkie lokalne pomiary na syntetycznej H2 nie obejmują rzeczywistej sieci bazy, dużych encji/specjalności, rozkładu ruchu organizacji, długiej stabilności ani invalidacji między węzłami. Kontenery badania są usuwane po wykonaniu; surowe logi pozostają w prywatnym katalogu `/tmp/shelfmark-cache-evaluation-d8rij2zi/`.
