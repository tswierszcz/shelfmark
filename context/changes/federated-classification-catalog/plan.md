# Centralny katalog i instancje organizacji — plan realizacji

## Cel

Wdrożyć architekturę opisaną w [design.md](design.md): wspólna wiedza o publicznych bibliotekach, lokalne dane firm, aktualizacje bez utraty korekt i integracja DT korzystająca z tej wiedzy. Implementacja etapów jest opisana w Progress i wynikach poniżej; plan nie stanowi zgody na wdrożenie produkcyjne.

## Kolejność i zależności

```text
A. Lokalna tożsamość pakietu i warstwa klasyfikacji
                         |
             +-----------+------------+
             |                        |
B. Centrala i snapshoty        Plan DT: fazy 0–3
             |                        |
C. Import i aktywacja katalogu         |
             +-----------+------------+
                         |
D. Wspólny pilotaż + plan DT: fazy 4–5
                         |
E. OIDC, jeśli wymagane przed pilotem — przesunąć wcześniej
                         |
F. Delty i OAuth Client Credentials — po ocenie potrzeby
```

DT można implementować po A, korzystając z lokalnych klasyfikacji i fixtures, bez czekania na pełną centralę. Przed produkcyjnym pilotem musi być wyłączony niejawny ruch klasyfikacyjny poza organizację. OIDC nie jest zależnością techniczną klasyfikacji; wymaganie SSO w organizacji może uczynić go warunkiem uruchomienia pilotażu.

## A. Lokalny model klasyfikacji

**Zmiany:** `packages`, kanoniczny klucz Maven, powiązanie istniejących bibliotek, taxonomy_key, rewizje lokalne/publiczne, deterministyczny resolver i efektywna projekcja kategorii. Nowe migracje bez edycji zastosowanych. Konwersja manual oraz github/llm do lokalnych rewizji legacy bez utraty źródła. Wyłączenie wymaganego OpenRouter w organization i rozdzielenie trybu klasyfikacji od statusu importu.

**Kryteria odbioru:**

- Dwie wersje jednego pakietu korzystają z publicznej klasyfikacji pakietu, a lokalny wyjątek wersji ma pierwszeństwo.
- Testy obejmują lokalne puste nadpisanie, usunięcie nadpisania, wycofanie rewizji, kategorię lokalną i brak klasyfikacji.
- Istniejące projekty, role i znaczniki strategiczne pozostają; nie są automatycznie przenoszone na pakiety.
- Migracja na kopii istniejącej bazy zachowuje efektywne kategorie; nie wywołuje sieci i nie publikuje danych.
- Organization Server uruchamia się bez OPENROUTER_API_KEY i nie wywołuje deps.dev/GitHub/LLM przy imporcie nieznanej biblioteki.
- Regresja ręcznego uploadu, raportu, dashboardu i wyborów strategicznych.

## B. Catalog Server i pierwsze wydanie

**Zmiany:** osobny punkt startowy i baza/migracje, publiczny seed zatwierdzony do publikacji, przegląd klasyfikacji, generator niezmiennych snapshotów, manifest/digests/podpis Ed25519, endpointy dystrybucji. Początkowo publikacja i provisionowanie tokenów przez narzędzie operatorskie zamiast rozbudowanego panelu. Polecenia nie wypisują sekretów do zwykłych logów; jednorazowe przekazanie tokenu ma osobny udokumentowany kanał.

**Dostęp:** indywidualne tokeny instalacji z hashami, datami ważności, catalog:read, rotacją i unieważnieniem. Klient organizacji otrzymuje jawnie skonfigurowany adres centrali i zaufany klucz publiczny. Brak endpointów uploadu SBOM i danych organizacji w serwerze katalogu.

**Kryteria odbioru:**

- Powtarzalny generator tworzy tę samą treść dla tych samych wejść; istniejącego release_id nie można nadpisać.
- Nieopublikowane/automated propozycje nie trafiają do reviewed.
- Brak tokenu, zły token, brak scope, wygaśnięcie i unieważnienie odmawiają pobrania. Token nie występuje w logach.
- Dwie syntetyczne instalacje pobierają identyczną paczkę i nie mają dostępu do metadanych konta drugiej instalacji.
- ETag/304 działa, pliki manifestu mają kontrolowane nazwy i rozmiary, hash odpowiada treści.
- Żaden serwer nie uruchamia migracji drugiej aplikacji. Obecne wdrożenie produkcyjne nie jest przełączane samą obecnością nowego kodu.

## C. Lokalna synchronizacja i aktywacja

**Zmiany:** klient pobierania snapshotów, staging, walidacja podpisu i plików, transakcyjna aktywacja/projekcja, podgląd różnic, rollback, UI pochodzenia i nadpisania. Okresowo można pobierać, aktywuje admin. Powiązane standardy zawieszane do przeglądu przy utracie poprawnego przypisania kategorii.

**Kryteria odbioru:**

- Uszkodzona paczka, zły podpis/klucz, nieznany schemat, za duży plik i rollback podszywający się pod latest nie zmieniają aktywnego katalogu.
- Awaria podczas importu pozostawia spójne poprzednie wydanie; wznowienie nie tworzy duplikatów.
- Aktywacja i równoczesna lokalna korekta nie gubią nadpisania. Jeden mechanizm blokowania/finalizacji chroni projekcję.
- Lokalna korekta ma pierwszeństwo przed nową rewizją publiczną. Wycofanie publicznej klasyfikacji nie reaktywuje starszej.
- Wycofany standard nie wywołuje retire; zatwierdzenie przez architekta jest jawne. UI pokazuje wydanie użyte przez raport.
- Cache publiczny nie zwiększa liczby faktycznie używanych bibliotek organizacji w dashboardzie.
- Wyłączenie centrali nie blokuje lokalnego logowania, raportów, korekt ani importu projektów.

## D. Integracja DT i pilotaż całości

Realizować [plan DT](../dependency-track-integration/plan.md) z resolverem klasyfikacji z A i cache z C. Zachować rozdział: DT dostarcza skład projektu, katalog dostarcza wiedzę, lokalny architekt podejmuje decyzje.

**Kryteria odbioru:**

- Import projektu klasyfikuje znane publiczne pakiety z cache; nieznane i wewnętrzne pozostają lokalnie do przeglądu.
- Rzeczywisty ruch wychodzący do centrali zawiera tylko ścieżki i identyfikatory wydań; mock rejestrujący ruch nie otrzymuje nazw projektu, purl ani SBOM.
- Zmiana katalogu, zmiana SBOM i lokalna korekta są rozpoznawalnymi, niezależnymi zdarzeniami.
- Organizacja przegląda wyniki na uzgodnionych projektach; zapisujemy pokrycie, błędy klasyfikacji, koszt, czas importu i dalsze decyzje.
- Runbook opisuje rozdzielone kopie zapasowe, klucze i rotację, brak połączenia z centralą, odzyskiwanie importu oraz wycofanie wydania.

## E. Firmowe logowanie OIDC

**Zmiany:** adapter OIDC do istniejących sesji, zewnętrzne tożsamości issuer/subject, preprovisionowanie dostępu lub allowlist, jawne mapowanie grup i lokalny admin awaryjny. Uzgodnić dostawcę IdP organizacji przed implementacją; użyć utrzymywanej biblioteki i discovery, nie własnej obsługi podpisów/tokenów. Backend realizuje Code + PKCE i walidację state/nonce/issuer/audience/czasu. Sesje zachowują obecny model ról.

**Kryteria odbioru:** poprawne logowanie i logout lokalny; odrzucenie podmienionego issuer/audience, złego/ponownego state i wygasłego tokenu; brak wejścia bez dopuszczenia użytkownika; ten sam e-mail z innym issuer/subject nie przejmuje konta; brak domyślnego admin; brak sekretów i tokenów dostępowych w przeglądarce/logach; regresja ról oraz udokumentowane odcięcie użytkownika/wygaśnięcie sesji. Testy z lokalnym IdP/mockiem oraz smoke na uzgodnionym IdP.

## F. Rozszerzenia po pomiarach

Delty wymagają testów łańcucha base_release_id, tombstones, luki i pełnej resynchronizacji. OAuth Client Credentials wymaga wybranego serwera autoryzacji oraz testów issuer/audience/scope/rotacji. Każde rozszerzenie dostaje osobny plan przed implementacją. Nie wdrażamy automatycznie AQL Artifactory, skanowania całego Central, publicznego zgłaszania korekt ani wielodostępnego hostingu organizacji.

## Weryfikacja i zasady repozytorium

Testy backendu: resolver, snapshot i podpis, autoryzacja maszynowa, transakcje/migracje i konkurencyjne aktualizacje. Frontend: podgląd aktywacji, rola admin/architect/viewer, lokalna korekta, stary katalog i błędy. E2E z dwoma odseparowanymi wdrożeniami organizacji i jednym katalogiem syntetycznym sprawdza rozdział danych oraz pracę bez centrali. Nie używa danych ani sekretów organizacji.

```sh
cd backend && go vet ./... && go test ./...
cd web && npm run typecheck && npm test && npm run build
```

Po utworzeniu scenariusza uruchomić dedykowany Playwright `tests/e2e/catalog-sync.spec.ts` oraz regresję uploadu/raportu według test-stack. Osobno zapisać wynik migracji na kopii danych i smoke OIDC/DT organizacji. Nie deklarować ich wykonania na podstawie samych mocków. Samo przygotowanie dokumentów nie wymaga uruchamiania aplikacji ani testów.

Nowe listy API zwracają `[]`; UI używa `?? []`. Tokeny motywu zamiast surowych palet. Nowe ustawienia wyłącznie z placeholderami w `.env.example`. Migracje numerowane i odwracalne z opisem potencjalnej utraty historii podczas down. Produkcyjny merge/deploy podlega obecnemu runbookowi.

## Progress

- [x] Projekt architektury i plan etapów zapisane w repo.
- [ ] A. Lokalny model klasyfikacji — kod i weryfikacja lokalna ukończone w [local-classification-model](../local-classification-model/plan.md); przed wdrożeniem pozostaje migracja na kopii rzeczywistej bazy.
- [x] B. Techniczny Catalog Server, podpisane wydania, przegląd i dystrybucja — pierwsze wydania syntetyczne zweryfikowane lokalnie. Realny publiczny seed pozostaje zbiorem propozycji do jawnego przeglądu przed publikacją produkcyjną.
- [x] C. Lokalna synchronizacja, staging, podgląd, transakcyjna aktywacja/rollback i UI — zweryfikowane na rzeczywistym katalogu i dwóch organizacjach; bez aktywacji produkcyjnej.
- [x] D — wspólny odbiór techniczny rzeczywistego DT 5.2.2 i podpisanego katalogu na syntetycznych BOM-ach.
- [x] D — symulacja przeglądu portfolio: 4 zespoły, 6 usług, decyzje architekta i hipotetyczne migracje, zgodnie z decyzją użytkownika o pracy bez organizacji.
- [ ] D — pilotaż portfolio organizacji, ocena trafności i dalsze decyzje produktowe.
- [ ] E. Firmowe logowanie OIDC, termin zależny od wymagań organizacji.
- [ ] F. Osobne plany rozszerzeń po pomiarach.


## Wynik etapu B — 2026-11-30

Dodano osobne `cmd/catalog-server` i `cmd/catalogctl`, bazę katalogu z własną parą migracji 0001/ledgerem oraz wspólny, mały `catalogprotocol` bez zależności od projektów, sesji czy DT. Zmiana nie przełącza istniejącego obrazu/wdrożenia. Oba runnery migracji mają wspólną blokadę sesyjną i odmowę użycia bazy drugiej aplikacji, również przy jednoczesnym starcie na pustej bazie i przy markerze w innym schemacie.

CLI importuje propozycje, pokazuje ich generation i umożliwia jawny przegląd/wycofanie. Nowa propozycja nie zmienia zatwierdzonego headu, a nieaktualna generation nie może zostać zatwierdzona. Publikacja serializuje odczyt/seq, zapisuje niezmienne bajty i podpis Ed25519. Pełny snapshot reviewed/withdrawn zawiera taksonomię, dowody i complete category sets. Jawne wycofanie ma pusty zestaw, bez reaktywacji wcześniejszej wiedzy. Wersja taksonomii jest digestem jej treści. Manifest envelope przenosi oryginalne bajty, a weryfikator sprawdza zaufany klucz, schemat, allowlistę, rozmiary, SHA-256 i referencje.

HTTP udostępnia tylko latest/manifest/dwa pliki i health. Token instalacji ma 256 losowych bitów; baza przechowuje tylko SHA-256, scope, expiry i revocation. Każde pobranie, w tym If-None-Match/304, wymaga aktywnego `catalog:read`. Dwie instalacje otrzymują identyczne bajty i nie mają tras metadanych innych kont. Brak tras SBOM/projektów/użytkowników organizacji. Klucze podpisujące i jednorazowe tokeny są dostarczane do nowych prywatnych plików, bez wypisywania sekretów na stdout.

Publiczny seed to trzy **propozycje** (Commons Lang, Guava, SLF4J) na podstawie oficjalnych źródeł, bez automatycznego importu ani zatwierdzenia. Test CLI opublikował wyłącznie syntetyczną klasyfikację; nie przedstawia jej jako produkcyjnej wiedzy publicznej. Procedury i ograniczenia v1: [docs/catalog-server.md](../../../docs/catalog-server.md).

Lokalny smoke `python3 tools/catalog-server/smoke.py` — PASS: rzeczywiste binaria CLI/HTTP, baza Postgres, niewidoczność propozycji w wydaniu, syntetyczny reviewed release, dwie instalacje, digests/ETag, revoke/disable i brak tokenów w logach. Testy Go obejmują dodatkowo weryfikację Ed25519 z odtworzonych odpowiedzi HTTP, kontrolę scope/expiry/rotation, immutable release, stale review, rollback migracji i tożsamość baz. Detektor wyścigów dla protokołu/serwera/CLI — PASS. `cd backend && go vet ./... && go test ./...` — PASS, catalog 264,4 s, rzeczywiste tymczasowe kontenery Postgres. Po końcowym doprecyzowaniu odmowy niepoprawnego token ID ponowiono testy protokołu/serwera/CLI. Pierwsza próba bramki wykryła regresję bezpiecznego komunikatu parse-error DATABASE_URL; poprawiono kolejność walidacji i ponowiono bramkę w całości.

Następny wycinek C: klient pobierania z jawnie skonfigurowanym trust anchorem, staging i podgląd, transakcyjna aktywacja/rollback oraz UI administratora. Aktualizacja źródła klasyfikacji nie powinna zwiększać inwentarza organizacji ani tracić lokalnych korekt. W tym wycinku nie dodano jeszcze pobierania/aktywacji do instancji organizacji i nie twierdzimy, że samo uruchomienie centrali zwiększa pokrycie raportów.


Dodatkowa regresja aplikacji organizacji: `CI=1 CLASSIFICATION_MODE=legacy E2E_PORT=8187 npx playwright test tests/e2e/sbom-upload-report.spec.ts tests/e2e/project-delete.spec.ts --reporter=line` — PASS, 3 testy z auth setup, 15,4 s, wraz z produkcyjnym buildem SPA. Po zmianie importów i kontroli błędnego token ID: `go vet ./...` oraz testy db/protocol/server/CLI — PASS. Nie zmieniano plików frontendu ani zastosowanych migracji organizacji.


## Wynik etapu C — 2026-11-30

Organization Server pobiera teraz pełny kanał przez klienta `catalogsync`, z jawnie provisionowanym tokenem i pierścieniem zaufanych publicznych PEM-ów. Brak ustawień wyłącza integrację, a niedostępność centrali nie blokuje startu. Konfiguracja wymaga trybu organization. Opcjonalny timer 5m–720h wykonuje tylko staging, nigdy aktywację. Żądania wychodzące są GET-ami po stałych ścieżkach, bez projektów/PURL/SBOM/query/body i bez redirectów. Podpis jest sprawdzany przed pobraniem plików i ponownie z integralnością całej paczki.

Migracja `0011_public_catalog_cache` przechowuje oryginalne bajty, źródło, najwyższą zweryfikowaną sekwencję, aktywny wskaźnik i audyt aktywacji. Staging jest idempotentny dla identycznych tożsamości/bajtów; konflikt ID/seq i niższy latest są odrzucane. Aktywacja weryfikuje zapisany podpis i przelicza podgląd pod wspólną blokadą projekcji. Skrót wiąże manifest, aktywne wydanie, lokalne rewizje/kategorie, biblioteki i standardy. Nieaktualny podgląd daje 409. Pełny publiczny head set i projekcja, zawieszenia standardów, wskaźnik i audyt przełączają się w jednej transakcji. Lokalna korekta i legacy mają pierwszeństwo. Rollback jest osobną jawną decyzją z uzasadnieniem, nie obniża high-water mark i nie czyści wcześniejszych zawieszeń.

Ekran Knowledge: admin pobiera/przegląda/aktywuje, architekt przegląda wpływ, viewer widzi aktywny stan. Raport projektu pokazuje pochodzenie i release ID przy publicznej klasyfikacji. Kategorie, flagi strategiczne i źródło raportu są obliczane w jednym zapytaniu/snapshocie; dashboard agreguje dane w transakcji read-only Repeatable Read. Cache dodaje pakiety wiedzy, nie rekordy libraries ani członkostwa projektu. Nowe wersje dziedziczą aktywną wiedzę lokalnie. Zachowane kategorie publiczne nie są usuwane ani mapowane po podobieństwie nazw; kolizja etykiety z kategorią lokalną wycofuje całą aktywację.

Weryfikacja:

- `go vet ./... && go test ./...` — PASS przed ostatnim doprecyzowaniem spójności dashboardu; catalog 236,8 s. Pełną bramkę uruchomiono ponownie po tej zmianie — PASS, catalog 228,0 s.
- `go test -race ./internal/catalog -run '^TestPublicCatalog' -count=1` i `go test -race ./internal/catalogsync ./cmd/shelfmark -count=1` — PASS. Obejmuje staging bez efektów, cache-only counts, nową wersję z cache, stare podglądy, jednoczesną korektę/aktywację, dwa requesty aktywacji, uszkodzony cache, replay/source conflict, zachowanie standardów przy rollback i down/up 0011. Klient sprawdza redirect, błędne/za duże dane, token/trust config i brak danych organizacji w requestach.
- Typecheck i Vitest — PASS, 10 plików / 90 testów; 5 nowych testów ekranu (role, pobranie bez aktywacji, podgląd/uzasadnienie, rollback i stale preview).
- Produkcyjny build SPA — PASS poza sandboxem (port prerendera).
- `python3 tools/catalog-server/organization_smoke.py` — PASS: rzeczywisty katalog i dwa osobne procesy/bazy organizacji, test przeglądarkowy download → preview → activate → report provenance, niezależna lokalna korekta/wycofanie, rollback z zachowaniem review standardu, dwa raporty przy wyłączonej centrali i restart organizacji offline. Playwright: 1 test, 2,5 s; pełny scenariusz i artefakty lokalne poza repo, kontenery usunięte. [Zapis wyniku](organization-smoke-results.json).
- Regresja legacy `sbom-upload-report.spec.ts` / `project-delete.spec.ts` — PASS, 3 testy z auth setup, 12,5 s, wraz z buildem. Standardowy config Playwright czyści PUBLIC_CATALOG_* żeby nie używać centrali organizacji.

Instrukcja konfiguracji/rotacji, ograniczenia i odtworzenie testu: [docs/catalog-server.md](../../../docs/catalog-server.md#organization-download-preview-and-activation-stage-c). Nie aktywowano produkcyjnego katalogu i nie zatwierdzano rzeczywistych propozycji seeda automatycznie. Następny etap D to pilotaż wspólnej wiedzy z DT na uzgodnionym portfolio; techniczny przepływ dwóch organizacji jest już powtarzalny. OIDC pozostaje osobną decyzją wdrożeniową, delty/OAuth osobnym dalszym zakresem.


Końcowe doprecyzowanie etapu C: aktywne handlery pobierania/podglądu/aktywacji są anulowane wraz z cyklem życia usługi przy shutdown, również bez timera. `TestPublicCatalogShutdownCancelsActiveFetch` sprawdza przerwanie aktywnego requestu bez oczekiwania na dwuminutowy budżet. Ponowiono pełną bramkę backendu oraz test z detektorem wyścigów integracji.

## Wynik technicznego etapu D — 2026-12-01

`python3 tools/dependency-track/catalog_pilot.py` — **PASS, 6 scenariuszy**, z rzeczywistym DT 5.2.2, skompilowanymi Organization Server / Catalog Server / catalogctl, osobnymi bazami katalogu i organizacji oraz Postgres 18 dla DT. Skrypt korzysta ze wspólnego przygotowania dotychczasowego pilotażu DT; własny projekt compose i prywatny katalog tymczasowy izolują każde uruchomienie. Procedura: [README](../../../tools/dependency-track/README.md#joint-signed-catalog--dt-pilot). [Wynik i zanonimizowane żądania do centrali](catalog-dt-pilot-results.json).

Import rzeczywistego eksportu z DT dał 3 biblioteki i pokrycie 0/3; staging nie zmienił raportu. Jawna aktywacja podpisanego wydania dała 2/3 publicznych klasyfikacji z release ID, bez nowego zadania DT i bez zwiększenia inwentarza o trzeci, nieużywany pakiet z katalogu. Aktywacja wraz z odczytem raportu trwała 0,263 s. Klasyfikacje są celowo syntetyczne: wynik mierzy propagację wiedzy, nie jej rzeczywistą trafność.

Lokalna korekta i wybór strategiczny przetrwały publiczne wycofanie obu używanych klasyfikacji. Historia synchronizacji DT pozostała niezmieniona podczas aktywacji i lokalnych decyzji. Po jawnym rollback, zatrzymaniu centrali i restarcie organizacji raport pozostał dostępny viewerowi. Kolejna zmiana BOM w działającym DT wprowadziła nową wersję Guava i syntetyczną bibliotekę wewnętrzną: nowa wersja otrzymała klasyfikację z zachowanego cache, wewnętrzna pozostała bez klasyfikacji, lokalna korekta i standard pozostały. Import trwał 1,024 s (enqueue → terminalny status z pollingiem 0,5 s); nie wygenerował żadnego żądania do centrali.

Rejestrator pomiędzy organizacją a rzeczywistą centralą zapisał 9 żądań. Wszystkie były GET po jawnej liście ścieżek kanału/wydań/manifestu/plików, bez query i body. Nagłówki poza Authorization miały wyłącznie statyczne wartości protokołu; token nie jest zapisywany w trace. Logi obu serwerów nie zawierały klucza DT, tokenu katalogu ani hasła pilotażu. Organization mode działał bez klucza OpenRouter. Nie mierzono finansowego kosztu ani całego ruchu hosta; zaobserwowany brak danych organizacji dotyczy połączenia do skonfigurowanej centrali.

Pierwszy przebieg ujawnił błąd końcowej asercji skryptu (nazwy ścieżek różniły się od istniejącego protokołu); po poprawie powtórzono pełny scenariusz na świeżych bazach. Sprawdzenie składni obu skryptów Python oraz `git diff --check` — PASS. Zmiana obejmuje narzędzia pilotażu i dokumentację; kod aplikacji, schema i frontend nie wymagały zmian. Procesy, kontenery i sieć testu zostały usunięte; prywatne artefakty pozostają w `/tmp/shelfmark-catalog-dt-pilot-q0wm304w/` poza repo.

Pozostają: portfolio i ocena organizacji, migracja kopii istniejącej bazy oraz decyzje dotyczące docelowego IdP i wdrożenia. Etap D nie jest zamknięty produktowo. Nie aktywowano produkcyjnego katalogu ani rzeczywistych propozycji publicznego seeda.

## Symulowany przegląd organizacji — 2026-12-01

Użytkownik nie dysponuje obecnie organizacją i wybrał symulację jej portfolio. Dodano fikcyjną Northstar Commerce: 4 zespoły jako metadane scenariusza, 6 projektów, 24 wystąpienia / 7 unikalnych bibliotek. `python3 tools/dependency-track/organization_pilot.py` — **PASS, 6 scenariuszy** na rzeczywistym DT 5.2.2 i lokalnych binariach Shelfmark / Catalog Server, z osobnymi bazami. Przygotowana publiczna wiedza dała pokrycie 23/24; wybór standardu HTTP wskazał trzy projekty; lokalne doprecyzowanie JSON usunęło mylący obszar redundancji i przetrwało kolejne publiczne wydanie. Trzy hipotetyczne migracje BOM, wykonane przy wyłączonej centrali, usunęły sygnał HTTP. Organizacja po restarcie zachowała końcowe raporty, viewer nie mógł zmienić standardu. Bez grafu analytics pozostał unknown i nie dostał flag wycofania; prywatny SDK pozostał bez klasyfikacji.

Końcowy skład to 22 wystąpienia (21 sklasyfikowanych), bez obszarów redundancji bezpośrednich zależności i bez zmniejszenia historycznego inwentarza. Pierwsza próba ujawniła wyłącznie błąd oczekiwanego licznika w skrypcie; po poprawce powtórzono pełny przebieg na świeżych bazach. Sprawdzenie składni Python i `git diff --check` — PASS. Procesy/kontenery posprzątane, pełne lokalne snapshots/BOM-y/logi pozostają w `/tmp/shelfmark-organization-pilot-m0j766z9/`.

Definicja i procedura: [README](../../../tools/dependency-track/README.md#simulated-organization-portfolio). [Interpretacja i decyzje](organization-simulation.md), [zapis metryk](organization-simulation-results.json). Klasyfikacje i zamienność HTTP są założeniami fikcyjnego scenariusza. Symulacja sprawdza tok decyzji, nie mierzy realnej trafności, oszczędności, kompatybilności kodu ani adopcji przez zespoły. Ocena rzeczywistego portfolio pozostaje osobnym odbiorem; nie blokuje już przygotowania i oceny scenariuszy na danych fikcyjnych. Nie zmieniano aplikacji, migracji ani produkcji.
