# Integracja Dependency-Track — plan implementacji

## Powiązanie z centralnym katalogiem

Plan uzupełnia [projekt centralnej wiedzy i lokalnych instancji](../federated-classification-catalog/design.md). Przed implementacją lokalnego importu wykonać etap A [planu katalogu](../federated-classification-catalog/plan.md): tożsamość pakietu, publiczne klasyfikacje i lokalne nadpisania. Nowe biblioteki najpierw korzystają z aktywnego cache katalogu. Brak klasyfikacji daje lokalny przegląd ręczny; nie uruchamia niejawnie OpenRouter/GitHub/deps.dev w organizacji. Poniższe odniesienia do kolejki klasyfikacji i odzyskiwania zadań dotyczą dotychczasowego mechanizmu i wymagają zastąpienia resolverem/cache albo jawnie włączonym przyszłym trybem lokalnym. Stan importu projektu pozostaje niezależny od stanu wiedzy o bibliotece. Produkcyjny pilot obejmuje także aktualizację katalogu; praca z mockami DT może ruszyć po etapie A bez gotowej centrali.

## Cel i wynik dla użytkownika

Architekt wybiera projekty z Dependency-Track (DT), synchronizuje ich zależności i otrzymuje raport Shelfmark bez ręcznego eksportowania oraz wgrywania SBOM-ów. Ponowna synchronizacja aktualizuje dane tego samego projektu. Nowe biblioteki korzystają z lokalnego resolvera klasyfikacji; nieznane pozostają do ręcznego przeglądu. Zapisane klasyfikacje i wybory strategiczne pozostają dostępne.

**Miejsce zapisu wyników:** Shelfmark, w obrębie wdrożenia danej organizacji. DT pozostaje źródłem danych o projektach i zależnościach. Integracja odczytuje DT i nie zapisuje tam klasyfikacji, standardów ani raportów. Ewentualny zapis zwrotny jest osobnym rozszerzeniem.

**Założenie wdrożeniowe:** jedna organizacja na instancję Shelfmark i jedna skonfigurowana instancja DT. Shelfmark ma dostęp sieciowy do DT. To nie jest projekt wielodostępnej usługi SaaS ani agenta przesyłającego dane poza organizację.

## Stan obecny i konsekwencje

- `backend/internal/catalog/project_handlers.go`: upload parsuje CycloneDX, tworzy biblioteki, zleca klasyfikację i zastępuje skład projektu. Operacja jest związana z handlerem HTTP; trzeba ją wydzielić do wspólnej usługi importu.
- `backend/internal/catalog/project.go`: projekty są wyszukiwane po nazwie bez rozróżniania wielkości liter. Nie wystarcza to dla projektów i wersji o osobnych UUID w DT.
- `backend/internal/db/migrations/0004_project_reports.up.sql`: nazwa projektu ma globalny unikalny indeks. Zmiana integracyjna musi rozwiązać kolizje nazw bez edytowania zastosowanej migracji.
- `backend/internal/catalog/project_sbom.go`: brak rozpoznawalnego grafu daje `is_direct = true`. Dla integracji potrzebna jest jawna wartość „unknown”, żeby brak danych nie tworzył pozornie pewnych kandydatów do wycofania.
- Katalog obsługuje tylko Maven. Biblioteki z innych ekosystemów są pomijane z podaniem przyczyn; użytkownik musi widzieć niepełne pokrycie importu.
- Kategoryzacja korzysta z deps.dev, GitHub i OpenRouter. Wdrożenie wewnętrzne samo w sobie nie zapewnia lokalnego przetwarzania klasyfikacji.
- `backend/internal/catalog/queue.go`: istnieje kolejka klasyfikacji bibliotek. Nie jest kolejką synchronizacji projektów; tych dwóch stanów nie należy utożsamiać.
- `backend/cmd/shelfmark/routes.go`: admin zarządza katalogiem i użytkownikami, architect projektami, architect/viewer czytają raporty. Admin nie otrzymuje automatycznie uprawnień architekta.

## Zakres pierwszego wydania

1. Jedno połączenie DT konfigurowane przez operatora, z kluczem tylko po stronie backendu.
2. Lista dostępnych projektów DT, stronicowanie i wybór konkretnych UUID przez architekta.
3. Synchronizacja ręczna wykonywana w tle, z trwałym statusem.
4. Raport projektu z nazwą i wersją źródłową, odnośnikiem do DT, czasem ostatniego sukcesu i ostrzeżeniami o jakości danych.
5. Synchronizacja okresowa wybranych projektów, domyślnie wyłączona do zakończenia pilotażu.
6. Zachowanie ostatniego poprawnego importu po błędzie oraz ponawianie synchronizacji.

Poza zakresem: zapis do DT, webhooki, Artifactory, masowe indeksowanie Central, nowe ekosystemy, pełna historia SBOM-ów i trendów, automatyczne łączenie wersji projektów, zmiana tożsamości bibliotek między wersjami, zarządzanie wyjątkami, multitenancy i agent dla zewnętrznego SaaS. Nie rozszerzamy teraz reguł zamienności bibliotek.

## Przepływ danych i odpowiedzialność

```mermaid
flowchart LR
    CI[Pipeline CI] -->|SBOM| DT[Dependency-Track]
    DT -->|REST API: projekty i CycloneDX| Client[Klient DT w Shelfmark]
    Client --> Import[Wspólna usługa importu]
    Import --> DB[(Postgres Shelfmark organizacji)]
    Import --> Resolver[Lokalny resolver klasyfikacji]
    Resolver --> DB
    DB --> Report[Raporty i standardy Shelfmark]
```

- DT odpowiada za aktualny inwentarz źródłowego projektu. Shelfmark zapisuje jego ostatnią poprawnie pobraną reprezentację.
- Shelfmark jest właścicielem klasyfikacji, ręcznych korekt, wyborów strategicznych, raportów i historii operacji synchronizacji.
- Jeden UUID DT odpowiada jednemu projektowi Shelfmark. Dwa UUID o tej samej nazwie lub różnych wersjach pozostają osobne i liczą się jako osobne projekty w agregatach. UI pokazuje wersję; pilot ocenia, czy taki zakres portfolio jest właściwy.
- Synchronizacja inwentarza i ukończenie klasyfikacji to osobne stany. Sukces importu nie oznacza, że każda biblioteka ma kategorię.
- Ręcznie przesłany projekt nie jest automatycznie łączony z projektem DT po nazwie. Dla projektu zarządzanego przez DT ręczny upload i usunięcie są odrzucane; architekt może zatrzymać synchronizację i zachować ostatnie dane.

## Kontrakt integracji i konfiguracja

Klient znajduje się w `backend/internal/dependencytrack/`; orkiestracja synchronizacji ma osobną warstwę, np. `backend/internal/integrations/`. Katalog udostępnia usługę importu bez zależności od klienta DT. Zapobiega to cyklowi importów Go.

Proponowane ustawienia (do `.env.example`, bez wartości sekretów):

- `DEPENDENCY_TRACK_API_URL`: adres backendowego API, nie UI.
- `DEPENDENCY_TRACK_UI_URL`: opcjonalny adres do odnośników w raportach, oddzielny od API.
- `DEPENDENCY_TRACK_API_KEY`: sekret używany wyłącznie przez backend; nigdy nie zwracany przez API Shelfmark.
- `DEPENDENCY_TRACK_INSTANCE_ID`: stały identyfikator logiczny źródła, niezależny od zmiany adresu serwera.
- `DEPENDENCY_TRACK_SYNC_INTERVAL`: opcjonalny interwał, domyślnie synchronizacja automatyczna wyłączona; początkowy interwał pilotażu 24h.
- `DEPENDENCY_TRACK_ALLOW_HTTP`: domyślnie false; jawny wyjątek dla lokalnego mocka lub uzgodnionej sieci wewnętrznej. TLS z weryfikacją certyfikatu; bez opcji pomijania weryfikacji.

Niekompletna konfiguracja integracji daje jednoznaczny błąd konfiguracji. Brak konfiguracji wyłącza integrację, zachowując dotychczasowe działanie Shelfmark. Awaria zdalnego DT nie blokuje uruchomienia aplikacji i czytania zapisanych raportów.

URL pochodzi z konfiguracji operatora, nie z żądania użytkownika. Klient nie przekazuje klucza na przekierowany obcy host. Stosuje timeout, limit rozmiaru odpowiedzi i stronicowanie. Limity dobieramy na próbce pilotażowej i dokumentujemy; przekroczenie limitu nie daje częściowego sukcesu.

Operacje do potwierdzenia w OpenAPI wdrożonej wersji:

- lista projektów i metadane projektu (kandydaci: `GET /api/v1/project`, `GET /api/v1/project/{uuid}`);
- eksport CycloneDX JSON: `GET /api/v1/bom/cyclonedx/project/{uuid}` z jawnymi parametrami formatu/wersji, jeżeli wymaga ich dana wersja;
- uwierzytelnianie i dokładny zakres uprawnień odczytu, w tym ograniczenia widoczności projektów.

Nie zakładamy, że dokumentacja `next` opisuje wersję organizacji. Pierwsza implementacja wspiera wersję potwierdzoną w fazie 0, zamiast deklarować kompatybilność ze wszystkimi wydaniami.

## Model danych

Nowe, kolejne numerowane pary migracji; etap A katalogu dodał `0008`, a wycinek integracyjny dodaje `0009_dependency_track`.

| Element | Proponowany kontrakt |
| --- | --- |
| `integration_sources` | UUID, rodzaj `dependency_track`, unikalny logiczny `instance_id`; bez klucza API w bazie |
| `project_sources` | unikalne `(source_id, external_project_uuid)`, unikalny `project_id`, nazwa i wersja DT, aktywność synchronizacji, ostatni sukces, skrót ostatniego inwentarza, następny termin |
| `project_sync_runs` | projekt źródłowy, powód manual/scheduled, stan queued/running/succeeded/failed/interrupted, czasy, lease i identyfikator wykonania, bezpieczny kod błędu, liczniki importu i pominięć |
| Zależności projektu | rola direct/transitive/unknown; raport API dodaje `dependency_role`, a `is_direct` staje się nullable dla unknown |

Nazwy: nowa migracja zastępuje globalną unikalność `lower(projects.name)` unikalnością tylko projektów ręcznych. Proponowane pole `projects.origin` z domyślnym `manual` i wartością `dependency_track` oraz częściowy indeks dla manual. Dostosować `FindOrCreateProject` i cel `ON CONFLICT`; zachować rozpoznawanie ręcznych projektów bez rozróżniania wielkości liter. Powiązanie źródła i projekt integracyjny powstają atomowo.

Migracja ról: zachować rozpoznane role z dotychczasowych danych, oznaczyć ich historyczne pochodzenie jako legacy/assumed i pokazać ostrzeżenie, dopóki nowy import ich nie zastąpi. Nie przedstawiać historycznego fallbacku jako potwierdzonej roli. Migracja down przywraca bool z unknown jako false i jawnie dokumentuje utratę informacji. Cofnięcie unikalności nazw wymaga wcześniejszego rozwiązania kolizji; down nie usuwa projektów automatycznie.

Przechowujemy ostatni inwentarz i historię operacji, bez pełnych archiwów SBOM. Historia wykonań ma określoną retencję, np. 90 dni. Zmiana organizacji/instancji pod istniejącym `instance_id` jest niedozwolona; operator tworzy nowe źródło.

## Reguły poprawności synchronizacji

1. **Idempotencja:** ponowny import tego samego UUID i zestawu współrzędnych/rol nie tworzy dodatkowego projektu ani biblioteki. Skrót obejmuje posortowany znormalizowany zestaw, role i wersję parsera. Zmiana metadanych projektu jest zapisywana nawet przy identycznym składzie.
2. **Atomowy inwentarz:** pełne pobranie i walidacja poprzedzają transakcję zastąpienia składu, metadanych źródła i zapisu sukcesu. Nie trzymamy transakcji podczas żądania HTTP. Kategorie i decyzje architekta nie są nadpisywane.
3. **Brak częściowego wyczyszczenia:** 401/403/404, timeout, niepełna odpowiedź, nieobsługiwana wersja BOM lub błąd parsowania zachowują poprzedni inwentarz. Brak projektu w listingu nie usuwa danych.
4. **Pominięcia:** import mieszany Maven/inne ekosystemy pokazuje liczniki i ostrzeżenia. Niepusty BOM dający zero obsługiwanych bibliotek nie zastępuje istniejących danych. Naprawdę pusty, poprawny BOM wymaga jawnego potwierdzenia ręcznej synchronizacji z opcją akceptacji pustego składu; harmonogram zachowuje stare dane i zgłasza ostrzeżenie. Potwierdzenie wiąże się z konkretnym UUID i skrótem pobranego pustego inwentarza.
5. **Role:** direct tylko przy dowodzie z grafu; transitive dla komponentów osiągalnych pośrednio z korzenia; brak korzenia, nieosiągalny komponent lub niepełny graf daje unknown. Przy duplikatach purla direct ma pierwszeństwo, unknown przed transitive. Unknown jest widoczne i nie daje automatycznej flagi retire.
6. **Jedno wykonanie na projekt:** trwałe zadania i lease w Postgresie; równoległe kliknięcia zwracają aktywne zadanie. Pracownik finalizuje zapis tylko z aktualnym tokenem lease, więc wygasłe wykonanie nie nadpisuje nowszego. Restart odzyskuje zadania po wygaśnięciu lease, harmonogram pomija nadmiar zaległych terminów.
7. **Klasyfikacja niezależna od importu:** tylko nowe lub oczekujące biblioteki potrzebują kolejki; ręczne kategorie i oznaczenia pozostają. Nie ustawiamy stanu succeeded importu w zależności od odpowiedzi LLM. Oczekujące klasyfikacje po awarii są okresowo odzyskiwane z bazy, nie tylko przy starcie procesu.
8. **Własność danych:** projekty DT nie są edytowane przez ręczny upload. Wyłączenie synchronizacji zachowuje projekt i raport. Aktywność źródła jest ponownie sprawdzana przy finalizacji zadania; wyłączony projekt nie zostaje zaktualizowany przez zadanie w toku.

## API Shelfmark i uprawnienia

Proponowane trasy, doprecyzowane z kontraktami odpowiedzi podczas implementacji:

| Trasa | Role | Działanie |
| --- | --- | --- |
| `GET /api/integrations/dependency-track` | admin, architect | stan konfiguracji, kompatybilność, ostatni błąd; bez sekretów |
| `POST /api/integrations/dependency-track/check` | admin | sprawdzenie połączenia i odczytu |
| `GET /api/integrations/dependency-track/projects` | architect | stronicowana lista projektów DT, stan wyboru |
| `POST /api/integrations/dependency-track/projects` | architect | zapis wyboru UUID i utworzenie powiązania |
| `POST /api/integrations/dependency-track/projects/{uuid}/sync` | architect | enqueue, `202` z identyfikatorem zadania |
| `PATCH /api/integrations/dependency-track/projects/{uuid}` | architect | włączenie/wyłączenie synchronizacji |
| `GET /api/projects/{projectID}/sync-runs` | architect, viewer | stronicowane statusy bez wewnętrznych szczegółów |

UUID w ścieżce zawsze rozwiązywany we właściwym skonfigurowanym źródle. Listy zwracają `[]`, nigdy null; frontend stosuje `?? []`. Dotychczasowe raporty zachowują dostęp architect/viewer. Odmowy dla wszystkich nowych tras są objęte testem tabeli ról. Klucz z DT i treści odpowiedzi zawierające sekrety nie trafiają do logów ani odpowiedzi błędów.

## Etapy implementacji

### Faza 0: Potwierdzenie kontraktu na danych organizacji

- Ustalić wersję DT, adres backendowego API, sposób uwierzytelnienia, zasięg widoczności i wariant wdrożenia Shelfmark. Korzystać z OpenAPI tej instancji.
- Pozyskać dopuszczone do użycia, zanonimizowane eksporty: pełny graf, brak grafu, różne wersje projektu i projekt mieszany. Do repo trafiają wyłącznie syntetyczne/zanonimizowane fixtures, bez kluczy i nazw organizacji.
- Sprawdzić zachowanie eksportu: korzeń, krawędzie, purle, wersja CycloneDX i wielkość. W razie utraty grafu przyjąć unknown; nie odtwarzać pewności z samego inventory.
- Wybrać kilka projektów pilotażu. Potwierdzić regułę osobnych UUID i warunki wysyłania publicznych współrzędnych do zewnętrznych usług klasyfikacji. W pierwszym pilotażu współrzędne wewnętrzne pomijamy przed jakimkolwiek wywołaniem zewnętrznym i raportujemy licznik pominięć; kryterium selekcji musi zostać ustalone na próbce. Ich klasyfikacja pozostaje rozszerzeniem.

**Odbiór:** `research.md` w katalogu zmiany z potwierdzonym kontraktem, wersją, ograniczeniami i zatwierdzonym zestawem syntetycznych fixtures. Brak dostępu do organizacji nie blokuje pracy na mockach, ale blokuje deklarację kompatybilności i uruchomienie pilotażu.

### Faza 1: Wspólny import i model danych

- Nowe migracje źródeł, zadań, tożsamości projektów i ról; stary import ręczny pozostaje funkcjonalny.
- Wydzielić usługę importu z handlera uploadu, transakcję finalizacji i jawne wyniki z licznikami.
- Rozszerzyć parser, raport Go/TS, regułę retire oraz UI o unknown i ostrzeżenie dla danych legacy. Uwzględnić rolę w zapytaniach organizacji/dashboardu: unknown nie liczy się jako potwierdzone direct.
- Ochronić projekty DT przed ręcznym zastąpieniem i usunięciem, bez zmiany uprawnień do projektów manual.

**Odbiór:** regresja ręcznego uploadu i raportu; transakcyjny rollback; migracja na świeżej i istniejącej bazie; osobne UUID o tych samych nazwach; unknown nie tworzy kandydata do wycofania.

### Faza 2: Klient DT i synchronizacja ręczna

- Klient HTTP, konfiguracja opcjonalna, stronicowanie, eksport JSON i kontrola limitów odpowiedzi.
- Trwałe enqueue/claim/finalize, lease z odzyskiwaniem i ograniczona liczba pracowników; bez sieciowego I/O w transakcji DB.
- API statusu, sprawdzenia połączenia, wyboru projektów, uruchomienia i wyłączenia synchronizacji.
- Błędy autoryzacji bez automatycznych prób; ograniczone ponowienia dla 429/5xx i problemów transportowych z backoff/jitter oraz ograniczonym `Retry-After`. Po wyczerpaniu prób zapis failed.

**Odbiór:** pełny import z mocka, drugi import bez duplikatów, zmiana nazwy bez zmiany projektu, awaria zachowująca raport, ponowienie po restarcie, dwa równoległe żądania bez podwójnej aktualizacji, brak klucza w logach/API.

### Faza 3: Interfejs integracji i raporty

- Trasa integracji, link w nawigacji zgodny z rolą, klient API w `web/app/lib/`.
- Admin: stan i test połączenia. Architect: wybór projektów z wersjami, synchronizacja, zatrzymanie, status i zrozumiałe błędy. Viewer: informacje o pochodzeniu i aktualności w raporcie.
- Rozdzielić komunikaty „inwentarz zsynchronizowany” i „klasyfikacja w toku”. Pokazać pominięte komponenty, unknown, stary raport po błędzie i potwierdzenie pustego składu.
- Korzystać z istniejących komponentów i tokenów `@theme`; bez surowych palet i sekretów w przeglądarce.

**Odbiór:** testy komponentowe stanów i ról oraz E2E wyboru projektu → importu → raportu → aktualizacji → błędu z zachowaniem danych.

### Faza 4: Synchronizacja okresowa i eksploatacja

- Harmonogram bazujący na terminach i blokadach w Postgresie; bez osobnej infrastruktury kolejki.
- Manual i scheduled korzystają z tych samych zadań i reguł. Ustalić TTL lease, odnowienia, timeout całego wykonania i budżet prób tak, by nie powstawały nieskończone zadania.
- Logi z identyfikatorami źródła/projektu/zadania, czasem trwania, licznikami i bezpiecznymi kodami błędów; odzyskiwanie klasyfikacji pending oraz retencja historii.
- Uzupełnić `.env.example` i `docs/runbook.md`: konfiguracja, rotacja klucza, CA, wyłączenie harmonogramu, restart, błędy odczytu i odzyskiwanie po awarii. Respektować listę agent-safe komend Fly.

**Odbiór:** testy kontrolowanego zegara bez długich sleepów, współbieżność dwóch pracowników, restart i wygaśnięcie lease, brak lawiny nadrabianych zadań, działająca aplikacja przy niedostępnym DT.

### Faza 5: Pilotaż i decyzja o rozszerzeniu

- Rozpocząć od ręcznego importu kilku uzgodnionych projektów. Porównać inwentarze i role z DT oraz oryginalnymi SBOM-ami.
- Zmierzyć pokrycie klasyfikacji, udział unknown/pominięć, czas i koszt klasyfikacji nowych bibliotek; z architektem ocenić trafność wskazań.
- Włączyć harmonogram dla wybranych projektów po poprawnym porównaniu danych; sprawdzić kolejną aktualizację i scenariusz awarii.
- Udokumentować wyniki oraz wybrać kolejny zakres: Artifactory, webhook BOM_PROCESSED albo rozszerzenie katalogu publicznego. Nie uruchamiać tych rozszerzeń automatycznie w ramach tego planu.

**Odbiór techniczny:** powtarzalna synchronizacja bez duplikatów i utraty ręcznych decyzji, aktualny raport ze wskazaniem źródła, poprawne zachowanie po awarii. **Ocena produktowa:** potwierdzone przez zespoły okazje do konsolidacji i uzgodnione następne działania; brak takich okazji zapisujemy jako wynik pilotażu, nie ukrywamy go zmianą metryk.

## Weryfikacja

Testy jednostkowe klienta przez `httptest`: nagłówki autoryzacji, brak przekazywania sekretu przy redirect, paginacja, anulowanie, limity, 401/403/404/429/5xx, uszkodzone i nieobsługiwane BOM-y. Parser: pełny/niepełny graf, korzeń, cykle, komponenty nieosiągalne i powtórzone purle. Testy integracyjne na Postgresie: atomowość, unikalności, stany i lease, rollback migracji na przygotowanych danych, ochrona źródeł i reguł strategicznych. Fixtures nie wywołują rzeczywistych usług organizacji.

Komendy po implementacji, zgodne z zakresem zmian:

```sh
cd backend && go vet ./... && go test ./...
cd web && npm run typecheck && npm test && npm run build
cd web && npx playwright test tests/e2e/dependency-track-sync.spec.ts tests/e2e/sbom-upload-report.spec.ts
```

E2E wymaga lokalnego środowiska opisanego w `context/foundation/test-stack.md`; rozbudować mock z `web/tests/e2e/mocks/` o DT, testując w trybie przeznaczonym do testów, bez ruchu do organizacji. Sam plan nie wymaga uruchamiania testów aplikacji. CI nie uruchamia obecnie Playwright; zaznaczyć osobno wyniki lokalnego E2E.

## Otwarte ustalenia przed pilotażem

- Wersja i rzeczywisty kontrakt DT oraz dostęp sieciowy z miejsca wdrożenia Shelfmark.
- Wybrane UUID/wersje projektów i widoczność konta integracyjnego.
- Zasady rozpoznawania i pomijania bibliotek wewnętrznych przed wywołaniami zewnętrznymi.
- Rozmiar eksportów, limity przetwarzania, interwał i budżet klasyfikacji.

Domyślne decyzje projektowe zapisano w planie; powyższe ustalenia wymagają danych organizacji, a nie blokują przygotowania kodu na mockach.

## Źródła i ograniczenia

Sprawdzone 2026-11-29:

- [DT REST API](https://docs.dependencytrack.org/integrations/rest-api/): OpenAPI dostępne z backendu konkretnego wdrożenia; mechanizm kluczy API.
- [DT File formats — dokumentacja next](https://dependencytrack.github.io/docs/next/reference/file-formats/): eksport BOM w CycloneDX; źródło orientacyjne, nie deklaracja zgodności z wersją organizacji.
- [DT Notifications](https://docs.dependencytrack.org/integrations/notifications/): webhook i BOM_PROCESSED jako przyszłe rozszerzenie, poza pierwszym wydaniem.
- Kod: `catalog/project_handlers.go`, `project.go`, `project_sbom.go`, `strategic.go`, `dashboard.go`, `queue.go`, `cmd/shelfmark/routes.go`, migracje `0002`–`0007`, `web/app/routes/redundancy.tsx`.

Nie wykonano połączenia z DT ani Artifactory organizacji, nie pobrano jej danych i nie zmieniono konfiguracji wdrożenia.

## Progress

- [x] Przygotowano plan na podstawie kodu i publicznej dokumentacji.
- [x] Faza 0: Kontrakt referencyjny DT 5.2.2 i samodzielnie wygenerowane BOM-y — zgodnie z decyzją użytkownika; środowisko organizacji pozostaje osobnym odbiorem wdrożeniowym.
- [x] Faza 1: Wspólny import i model danych — migracja 0009, atomowy import i role unknown.
- [x] Faza 2: Klient DT i synchronizacja ręczna — kontrakt zweryfikowany na mockach, trwałe zadania, lease i odzyskiwanie.
- [x] Faza 3: Interfejs integracji i raporty — role admin/architect/viewer, stany importu, metadane źródła i potwierdzenie pustego inwentarza.
- [x] Faza 4: Synchronizacja okresowa i eksploatacja — opcjonalny harmonogram, retencja, ograniczone odzyskiwanie i logi.
- [x] Faza 5 — odbiór techniczny na DT 5.2.2: pełny backend/API, aktualizacja, awaria, restarty, odzyskiwanie i rzeczywisty harmonogram; 13 scenariuszy PASS.
- [ ] Faza 5 — pilotaż organizacji i ocena produktowa: środowisko docelowe, istniejąca baza i trafność raportów dla zespołów.

## Wynik wycinka ręcznej synchronizacji — 2026-11-29

Implementacja faz 1–3 jest gotowa do przeglądu. Podstawa kontraktu, limity i ograniczenia: [research.md](research.md). Brak dostępu do organizacji nie został zastąpiony deklaracją kompatybilności; faza 0, migracja na kopii rzeczywistej bazy i pilotaż nadal wymagają danych organizacji. Faza 4 (harmonogram i retencja) została dodana w kolejnym wycinku opisanym poniżej.

Weryfikacja:

- `cd backend && go vet ./... && go test ./...` — PASS, rzeczywiste tymczasowe kontenery Postgres; catalog 270 s. Po doprecyzowaniu blokad i przypadków grafu ponowiono testy DT/resolvera/klienta oraz role API.
- `cd web && npm run typecheck && npm test` — PASS, 9 plików / 84 testy. Produkcyjny build uruchomiony także w obu zestawach E2E — PASS.
- `CI=1 E2E_PORT=8187 npx playwright test --config playwright.dt.config.ts tests/e2e/dependency-track-sync.spec.ts --reporter=line` — PASS, 2 testy wraz z auth setup; wybór, aktualizacja wersji/składu, unknown, zachowanie raportu po błędzie, odnośnik do DT i potwierdzenie pustego składu. Bez OpenRouter API key.
- `CI=1 CLASSIFICATION_MODE=legacy E2E_PORT=8187 npx playwright test tests/e2e/sbom-upload-report.spec.ts tests/e2e/project-delete.spec.ts --reporter=line` — PASS, 3 testy wraz z auth setup; ręczny upload, raport, ponowny upload i usunięcie projektu.
- Testy Postgres obejmują idempotencję, współbieżne enqueue, rollback importu, utrzymanie lokalnej korekty, wygaśnięcie tokenu/odzyskiwanie, wyłączenie zadania w toku, ochronę managed project oraz migrację/downgrade z odmową przy kolizji nazw. Fixture v8 nie jest kopią rzeczywistej bazy.


## Wynik synchronizacji okresowej i eksploatacji — 2026-11-30

Faza 4 jest zaimplementowana. Migracja `0010_dependency_track_schedule` dodaje trwały termin synchronizacji, interwał źródła i licznik odzyskiwania. Domyślnie harmonogram pozostaje wyłączony; operator może włączyć np. `DEPENDENCY_TRACK_SYNC_INTERVAL=24h` po ręcznej weryfikacji pilotażu. Zmiana interwału resetuje terminy; restart przy tym samym interwale je zachowuje. Nowy/ponownie włączony projekt otrzymuje termin na kolejnym przebiegu maintenance.

Harmonogram blokuje źródło w Postgresie i obsługuje maksymalnie 100 zaległych projektów na przebieg. Zaległość daje jedno zadanie na projekt, a aktywne zadanie ręczne/odzyskane konsumuje termin. Manual i scheduled używają tych samych claim/finalize; scheduled nigdy nie akceptuje pustego składu. Pracownik ma budżet 2 minuty i lease 3 minuty (bez potrzeby odnowienia); maksymalnie dwa odzyskania po wygaśnięciu lease, potem bezpieczny kod `recovery_exhausted`. Kolejny zwykły termin harmonogramu pozostaje niezależny od tej granicy.

Maintenance działa osobno od żądań do DT, na starcie i co minutę: harmonogram, retencja i lokalne odzyskiwanie pending. Retencja usuwa terminalne wykonania starsze niż 90 dni, po maksymalnie 1000 na przebieg, zachowując ostatni terminalny wynik projektu i aktywne zadania. Logi zawierają identyfikatory, powód, czas, liczniki i bezpieczne kody. API/UI pokazują interwał i kolejny termin. Konfiguracja i procedury są opisane w `.env.example` oraz `docs/runbook.md`.

Weryfikacja:

- `cd backend && go vet ./... && go test ./...` — PASS; catalog 241,8 s, tymczasowe kontenery Postgres.
- `cd backend && go test -race ./internal/catalog -run 'TestProjectSync' -count=1` — PASS; równoległe claim dwóch pracowników oraz harmonogram/retencja na Postgresie.
- Testy z kontrolowanym czasem obejmują opt-in, współbieżne harmonogramy, brak lawiny zaległych zadań, aktywny manual, wyłączenie/ponowne włączenie, zmianę interwału i zachowanie terminów po restarcie. Postgres weryfikuje też zatrzymanie odzyskiwania, odmowę starego tokenu, pusty scheduled bez zmiany raportu, limit retencji, zachowanie ostatniego wyniku oraz down/up migracji 0010.
- `cd web && npm run typecheck && npm test` — PASS; 9 plików / 85 testów, w tym prezentacja terminu harmonogramu.
- `cd web && npm run build` — PASS po uruchomieniu poza sandboxem (prerender wymaga lokalnego portu).
- `CI=1 E2E_PORT=8187 npx playwright test --config playwright.dt.config.ts tests/e2e/dependency-track-sync.spec.ts --reporter=line` — PASS; 2 testy wraz z auth setup, 25,3 s. Lokalna baza Docker została uruchomiona przed testem. E2E sprawdza regresję ręcznego przepływu przy domyślnie wyłączonym harmonogramie; terminy i współbieżność harmonogramu sprawdzają testy Postgres.

Nie zmieniono konfiguracji produkcji ani nie wykonano połączenia z DT organizacji. Fazy 0 i 5 pozostają otwarte: potwierdzenie kontraktu, próbki organizacji, test na kopii rzeczywistej bazy i pilotaż.


## Wybór najnowszej wersji i własnych próbek — 2026-11-30

Użytkownik zdecydował, aby użyć najnowszego stabilnego DT oraz samodzielnie pobrać lub wygenerować BOM-y. Ten zakres zastępuje wymóg danych organizacji jako warunku technicznej fazy 0. Wybrano **5.2.2**, potwierdzone przez GitHub Releases API i działający serwer. Dodano odizolowany compose, probe upload/eksport, pięć własnych wejść CycloneDX 1.5, ich rzeczywiste eksporty z DT i opcjonalny test klienta/importu na rzeczywistym DT. Szczegóły, uprawnienia i wyniki: [research.md](research.md), instrukcja: [README środowiska](../../../tools/dependency-track/README.md).

Testy eksportów i live — PASS. Referencyjna faza 0 jest zamknięta; techniczny fragment fazy 5 obejmuje teraz rzeczywiste pobranie z DT i powtarzalny import pięciu UUID. Ocena raportów przez organizację, jej sieć/CA, istniejąca baza oraz pilotaż produkcyjny pozostają otwarte. W tym kroku nie zmieniano konfiguracji produkcji ani kontraktu adaptera: potwierdzono istniejące endpointy v1 na 5.2.2.


## Odbiór techniczny pilotażu — 2026-11-30

Uruchomiono `python3 tools/dependency-track/pilot.py`: pełny skompilowany backend Shelfmark, osobny Postgres 16, rzeczywisty DT 5.2.2 z Postgres 18 i samodzielnie wygenerowane BOM-y. Żądania przechodzą przez logowanie i publiczne API admin/architect/viewer oraz produkcyjny pracownik synchronizacji. Wynik: **13 scenariuszy PASS**; metryki: [pilot-results.json](pilot-results.json), procedura: [README](../../../tools/dependency-track/README.md#full-workerapi-technical-pilot).

Potwierdzono ręczny import, unknown/pominięcia, zmianę składu i metadanych UUID, zachowanie lokalnej klasyfikacji i wyboru strategicznego, raport viewera po zatrzymaniu DT, start Shelfmark przy niedostępnym źródle, ponowienie po przywróceniu DT i odzyskanie wygasłego lease po restarcie. Jedno rzeczywiste wykonanie harmonogramu `1m` zakończyło się po 60,459 s. Następny termin został przyspieszony w testowej bazie, aby sprawdzić pusty scheduled bez kolejnego oczekiwania; odmowa zachowała raport. Ręczne potwierdzenie pustego składu wyczyściło wyłącznie membership. Wyłączony projekt odrzucił sync; katalog zawierał cztery unikalne biblioteki po zmianach, bez duplikatów. Log nie zawierał klucza DT ani hasła kont pilotażu.

Czasy początkowych importów: 0,524 / 1,020 / 1,020 s; aktualizacja 0,526 s; błąd niedostępności DT 39,242 s w tej sieci; start Shelfmark przy awarii DT 0,920 s. To małe próbki i pomiar enqueue → zaobserwowany terminalny status (polling 0,5 s), nie benchmark przepustowości. Początkowe pokrycie klasyfikacji wyniosło 0/3 w każdej próbce bez cache katalogu; pojedyncza ręczna korekta dała 1/2 po aktualizacji. Brak grafu: 3/3 unknown. Mieszany BOM: 3/4 komponenty obsługiwane, 1/4 pominięty. Tryb `organization`, bez skonfigurowanego OpenRouter.

**Decyzja o kolejnym zakresie:** gotowy jest odbiór techniczny konektora referencyjnego. Najpierw rozwijać aktywny cache klasyfikacji publicznych zgodnie z osobnym planem katalogu, bo sam import nie poprawia pokrycia wiedzy. Artifactory i webhooki pozostają poza tym wycinkiem. Nie włączono harmonogramu produkcyjnego. Ocena trafności konsolidacji wymaga rzeczywistego portfolio i architekta organizacji; syntetyczna kategoria/wybór strategiczny w teście sprawdzają trwałość decyzji, nie ich przydatność biznesową.

Środowisko testowe zostało automatycznie usunięte po pilotażu. Zapisane fixtures w repo pozostają niezmienione; nowe wejścia, logi i manifest z lokalnym kluczem są w `/tmp/shelfmark-dt-pilot/`, poza repo. Poprzednie próby ujawniły dwa błędy skryptu (wybór po skróconej nazwie zamiast PURL i zbyt krótki limit oczekiwania); skrypt poprawiono i pełną weryfikację powtórzono od świeżych baz. Kod produkcyjny nie wymagał zmian.

## Wspólny odbiór z katalogiem — 2026-12-01

Po etapie C katalogu uruchomiono dodatkowy techniczny pilotaż `tools/dependency-track/catalog_pilot.py`: **6 scenariuszy PASS**, rzeczywisty DT 5.2.2 i podpisane wydania z rzeczywistego Catalog Server. Potwierdzono poprawę pokrycia 0/3 → 2/3 po aktywacji, zachowanie lokalnych korekt/standardów i import kolejnej wersji z cache po zatrzymaniu centrali. Aktualizacja katalogu i lokalne decyzje nie zmieniały historii zadań DT; kolejny import nie wysłał żądania do centrali. Pełny wynik, ograniczenia i trace: [plan katalogu, etap D](../federated-classification-catalog/plan.md#wynik-technicznego-etapu-d--2026-12-01). To weryfikacja przepływu na syntetycznych etykietach, bez zamykania oceny produktowej portfolio organizacji.
