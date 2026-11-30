# Dependency-Track — kontrakt implementacji na mockach

Data: 2026-11-29. Stan: kontrakt publiczny i syntetyczne fixtures; zgodność z instancją organizacji niepotwierdzona. Nie wykonano połączenia z jej DT i nie pobrano danych ani sekretów.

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

OpenAPI i wersja faktycznej instancji, uprawnienia odczytu, topologia sieci/CA, dopuszczone przykłady BOM, projekty pilotażu i reprezentatywne wielkości. Faza 0 pozostaje otwarta. Migracja na fixture nie zastępuje sprawdzenia na odseparowanej kopii rzeczywistej bazy.


## Dane do zamknięcia fazy 0 i uruchomienia pilotażu

| Potrzebne ustalenie | Materiał do weryfikacji | Kryterium gotowości |
| --- | --- | --- |
| Wersja i kontrakt DT | Numer wersji oraz OpenAPI backendu danej instancji, bez sekretów | Potwierdzone endpointy projektów/eksportu, parametry, paginacja i format odpowiedzi |
| Dostęp sieciowy i CA | Docelowe miejsce uruchomienia Shelfmark, adres API/UI, sposób zaufania prywatnemu CA | Shelfmark ma dostęp do API z weryfikacją TLS |
| Konto integracyjne | Uzgodniony zakres widoczności; klucz przekazany wyłącznie przez backendowy magazyn sekretów | Odczyt wybranych UUID i eksportu BOM bez uprawnień do zapisu |
| Dane referencyjne | Dopuszczone, zanonimizowane BOM-y: graf pełny/niepełny, brak grafu, mieszany ekosystem i różne wersje projektu | Porównane liczby komponentów, role i przyczyny pominięć; eksport mieści się w limitach |
| Projekty i biblioteki wewnętrzne | Lista UUID/wersji pilotażu i reguła rozpoznawania współrzędnych wewnętrznych | Zatwierdzony zakres; lokalne `organization` bez automatycznych usług zewnętrznych |
| Migracja i odbiór | Odseparowana kopia rzeczywistej bazy oraz porównanie raportu z eksportem DT | Migracje 0009/0010 przechodzą; ponowny import bez duplikatów; błąd zachowuje dane |

Kolejność pilotażu: potwierdzić powyższe materiały → wykonać ręczny import kilku wybranych UUID → porównać inwentarze i role → przetestować aktualizację i awarię → uzgodnić interwał i dopiero wtedy włączyć harmonogram. Zapisać pokrycie klasyfikacji, udział unknown/pominięć, czas synchronizacji oraz ocenę trafności raportu przez architekta. Na obecnym etapie te pola pozostają niepotwierdzone; nie są zastępowane wynikami syntetycznych testów.
