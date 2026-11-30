# Dependency-Track — kontrakt referencyjny 5.2.2

Aktualizacja: 2026-11-30. Zgodnie z decyzją użytkownika wybrano najnowsze stabilne wydanie **5.2.2** (opublikowane 2026-11-18) i samodzielnie wygenerowano syntetyczne BOM-y. Kontrakt został potwierdzony na rzeczywistej lokalnej instancji tego wydania, nie tylko na mockach. Nie korzystano z danych ani sekretów organizacji.

## Podstawa adaptera

- [Oficjalna dokumentacja REST API](https://docs.dependencytrack.org/integrations/rest-api/) wskazuje OpenAPI backendu jako źródło kontraktu konkretnego wdrożenia.
- [Publiczny OpenAPI projektu](https://github.com/DependencyTrack/docs/blob/main/docs/reference/api/openapi-v1.yaml) opisuje eksport CycloneDX inventory i parametry format/variant/version.
- [Formaty plików — dokumentacja next](https://dependencytrack.github.io/docs/next/reference/file-formats/) opisują BOM inventory. To źródło orientacyjne, bez deklaracji obsługi konkretnej wersji organizacji.

Implementowany adapter: GET /api/v1/project z pageNumber/pageSize i X-Total-Count, GET /api/v1/project/{uuid}, GET /api/v1/bom/cyclonedx/project/{uuid}?format=json&variant=inventory&version=1.5. Uwierzytelnianie X-Api-Key wyłącznie w backendzie, bez przekierowań. Konfiguracja dopuszcza bazowy origin oraz ścieżkę kończącą się /api albo /api/v1, w tym prefiks reverse proxy.

## Syntetyczne dowody

Mock w web/tests/e2e/mocks/external-apis-mock.mjs: dwa UUID o tej samej nazwie i innych wersjach, pełny/zmieniony skład, brak grafu, 401 i pusty inwentarz. Sterowanie istnieje wyłącznie w lokalnym mocku. E2E używa osobnego playwright.dt.config.ts: organization mode, pusty klucz OpenRouter, lokalny mock DT i sztuczny klucz.

Unit/integration fixtures: graf z korzeniem, brak grafu, brak węzła, nieosiągalne komponenty, nieobsługiwany ekosystem, nieobsługiwana wersja, błędny JSON. Parser obsługuje CycloneDX JSON 1.4–1.6; eksport adaptera jawnie żąda 1.5.

## Limity pierwszego wycinka

Lista do 100 projektów/żądanie w kliencie (API Shelfmark: 25), limit listy 2 MiB, metadanych projektu 1 MiB, eksportu 10 MiB / 50 tys. komponentów. Timeout HTTP 20 s, do 3 prób tylko dla transportu, 429 i 5xx, backoff z jitter, Retry-After ograniczony do 3 s. Pracownik: 1 zadanie jednocześnie, budżet 2 min i lease 3 min; bez przedłużania, wykonanie dłuższe niż budżet jest przerywane. Lease/token są ponownie kontrolowane przy zapisie sukcesu. Restart odzyskuje wygasłe zadanie jako nowy run, zachowując przerwaną próbę w historii.

Aktualizacja 2026-11-30: faza 4 dodaje opcjonalny harmonogram (`DEPENDENCY_TRACK_SYNC_INTERVAL`, domyślnie wyłączony), retencję 90 dni z zachowaniem ostatniego terminalnego wyniku oraz maksymalnie dwa odzyskania po wygaśnięciu lease. Pozostaje jeden pracownik na proces; blokady Postgresa koordynują wiele procesów. Historia API ograniczona do 50 ostatnich wykonań projektu. Szczegóły konfiguracji i eksploatacji: [runbook](../../../docs/runbook.md#dependency-track-synchronization).

## Przed pilotem nadal wymagane

Techniczna faza 0 dla wybranej wersji referencyjnej jest zakończona: 5.2.2, OpenAPI z działającego serwera, klucz VIEW_PORTFOLIO i samodzielnie wygenerowane dane. Przed wdrożeniem do organizacji pozostają jej sieć/CA, widoczność projektów, reprezentatywne wielkości oraz migracja na odseparowanej kopii rzeczywistej bazy. Nie blokują testów referencyjnej wersji ani pracy na syntetycznych próbkach.


## Dane do zamknięcia fazy 0 i uruchomienia pilotażu

| Potrzebne ustalenie | Materiał do weryfikacji | Kryterium gotowości |
| --- | --- | --- |
| Wersja i kontrakt DT | Numer wersji oraz OpenAPI backendu danej instancji, bez sekretów | Potwierdzone endpointy projektów/eksportu, parametry, paginacja i format odpowiedzi |
| Dostęp sieciowy i CA | Docelowe miejsce uruchomienia Shelfmark, adres API/UI, sposób zaufania prywatnemu CA | Shelfmark ma dostęp do API z weryfikacją TLS |
| Konto integracyjne | Uzgodniony zakres widoczności; klucz przekazany wyłącznie przez backendowy magazyn sekretów | Odczyt wybranych UUID i eksportu BOM bez uprawnień do zapisu |
| Dane referencyjne | Dopuszczone, zanonimizowane BOM-y: graf pełny/niepełny, brak grafu, mieszany ekosystem i różne wersje projektu | Porównane liczby komponentów, role i przyczyny pominięć; eksport mieści się w limitach |
| Projekty i biblioteki wewnętrzne | Lista UUID/wersji pilotażu i reguła rozpoznawania współrzędnych wewnętrznych | Zatwierdzony zakres; lokalne `organization` bez automatycznych usług zewnętrznych |
| Migracja i odbiór | Odseparowana kopia rzeczywistej bazy oraz porównanie raportu z eksportem DT | Migracje 0009/0010 przechodzą; ponowny import bez duplikatów; błąd zachowuje dane |

Kolejność pilotażu: potwierdzić powyższe materiały → wykonać ręczny import kilku wybranych UUID → porównać inwentarze i role → przetestować aktualizację i awarię → uzgodnić interwał i dopiero wtedy włączyć harmonogram. Zapisać pokrycie klasyfikacji, udział unknown/pominięć, czas synchronizacji oraz ocenę trafności raportu przez architekta. Wersja, kontrakt, odczyt i przykładowe BOM-y są już zweryfikowane dla lokalnej instancji referencyjnej. Pozostałe pola dotyczą przyszłego wdrożenia organizacji i oceny produktowej.


## Potwierdzenie na działającym DT 5.2.2 — 2026-11-30

Najnowsze stabilne wydanie ustalono przez GitHub Releases API (`releases/latest`): [5.2.2](https://github.com/DependencyTrack/dependency-track/releases/tag/5.2.2), nie prerelease. Oficjalny obraz pobrany jako `ghcr.io/dependencytrack/apiserver:5.2.2`, digest `sha256:cd5bed12ff30fd36980dbee2d6c3b177c37b99c63b60f5a5b15fbca0b31d0f38`. `/api/version` potwierdziło 5.2.2. Osobny Postgres 18, sieć Docker internal, wyłączone telemetry i task scheduler; brak połączeń z DT organizacji.

Powtarzalne środowisko i komendy: [tools/dependency-track](../../../tools/dependency-track/README.md). Wejścia i rzeczywiste eksporty: `backend/internal/catalog/testdata/dependency-track/5.2.2/`. Zapisano też wycinek GET OpenAPI z działającego serwera. Wygenerowany klucz odczytu pozostaje wyłącznie w `/tmp`, poza repo.

Potwierdzono wszystkie trzy używane endpointy v1, X-Api-Key, paginację z X-Total-Count, format/variant/version eksportu i odczyt samych metadanych. `VIEW_PORTFOLIO` wystarcza w domyślnej konfiguracji kontroli dostępu; próba utworzenia projektu tym kluczem daje 403. Nie deklarujemy tą próbą zachowania niestandardowych reguł ACL organizacji. V1 jest oznaczone w OpenAPI jako maintenance mode; migracja do v2 jest przyszłym zakresem, a v1 w 5.2.2 działa.

| Wygenerowany BOM | Komponenty DT | Maven w Shelfmark | Pominięte | Direct / transitive / unknown |
| --- | ---: | ---: | ---: | --- |
| pełny graf | 3 | 3 | 0 | 2 / 1 / 0 |
| brak grafu | 3 | 3 | 0 | 0 / 0 / 3 |
| niepełny graf | 3 | 3 | 0 | 2 / 1 / 0 |
| mieszany Maven/npm | 4 | 3 | 1 | 2 / 1 / 0 |
| pusty | 0 | 0 | 0 | 0 / 0 / 0; wymaga ręcznego potwierdzenia |

DT zmienia referencje na własne UUID i emituje jawny węzeł liścia, którego brakowało w próbce niepełnego grafu. Wynikowe role dotyczą eksportu DT; nie są kopią ról wyliczonych z wejścia. Przy całkowitym braku grafu eksport zawiera puste krawędzie korzenia i komponentów, a Shelfmark zachowuje unknown.

Weryfikacja: probe — PASS, upload/poll/export pięciu BOM-ów, paginacja i odmowa zapisu dla klucza odczytu. `SHELFMARK_DT_LIVE_MANIFEST=/tmp/shelfmark-dt-5.2.2/live.json go test ./internal/catalog -run 'TestDependencyTrack(522Exports|Live)$' -count=1 -v` — PASS, 4,39 s; rzeczywisty klient HTTP DT oraz tymczasowy Postgres Shelfmark. Pięć osobnych UUID z wersjami, dwukrotny import, brak duplikatów bibliotek, poprawne raporty i zachowanie po zapisanym błędzie. Normalne CI korzysta z zapisanych eksportów; live test jest jawnie opcjonalny.


## Pełny pracownik/API i harmonogram — 2026-11-30

Odbiór techniczny rozszerzono o rzeczywisty proces Shelfmark i jego kolejkę synchronizacji: **13 scenariuszy PASS**. [Wyniki pilotażu](pilot-results.json), [opis i ograniczenia](plan.md#odbiór-techniczny-pilotażu--2026-11-30). Importy 0,524–1,020 s dla trzech bibliotek; rzeczywisty harmonogram 1m: 60,459 s do sukcesu. Test zatrzymał DT, sprawdził zachowanie raportu, restart Shelfmark przy awarii źródła i ponowienie po powrocie. Lokalna korekta i standard przetrwały aktualizację i restarty. Wygasły lease odzyskał rzeczywisty pracownik; termin pustego scheduled przyspieszono w testowej bazie. Podstawowy cache był pusty, więc bez korekty pokrycie klasyfikacji wynosiło 0/3 — potwierdza to potrzebę niezależnego zasilania wiedzy, nie błąd inwentarza. Wszystkie dane były syntetyczne; zgodność środowiska docelowego i produktowa trafność wskazań pozostają do oceny organizacji.
