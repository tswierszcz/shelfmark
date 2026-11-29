# Centralny katalog i instancje organizacji — plan realizacji

## Cel

Wdrożyć architekturę opisaną w [design.md](design.md): wspólna wiedza o publicznych bibliotekach, lokalne dane firm, aktualizacje bez utraty korekt i integracja DT korzystająca z tej wiedzy. Plan nie obejmuje rozpoczętej implementacji ani zgody na wdrożenie produkcyjne.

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

- [x] Projekt architektury i plan etapów zapisane w repo; implementacja nie rozpoczęta.
- [ ] A. Lokalny model klasyfikacji — kod i weryfikacja lokalna ukończone w [local-classification-model](../local-classification-model/plan.md); przed wdrożeniem pozostaje migracja na kopii rzeczywistej bazy.
- [ ] B. Catalog Server i pierwsze wydanie.
- [ ] C. Lokalna synchronizacja i aktywacja.
- [ ] D. Integracja DT i pilotaż całości.
- [ ] E. Firmowe logowanie OIDC, termin zależny od wymagań organizacji.
- [ ] F. Osobne plany rozszerzeń po pomiarach.
