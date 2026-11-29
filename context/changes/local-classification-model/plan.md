# Lokalny model klasyfikacji — etap A

## Wynik

Wersje pakietu dziedziczą wspólną wiedzę. Administrator może zastąpić pełny zestaw kategorii dla pakietu albo pojedynczej wersji, także pustym zestawem, lub przywrócić dziedziczenie. Instancja organization nie wymaga klucza OpenRouter i klasyfikuje wyłącznie z lokalnej wiedzy. Obecne rekordy bibliotek, projekty, role i decyzje strategiczne zachowują tożsamość.

Źródło: [architektura](../federated-classification-catalog/design.md) i [etap A](../federated-classification-catalog/plan.md).

## 1. Tożsamość i migracja

- Nowa para migracji 0008: packages, libraries.package_id, jawne taxonomy_key publicznych kategorii i przestrzeń local dla pozostałych.
- Maven: zdekodowane groupId/artifactId, bez wersji, kwalifikatorów i subpath; wielkość liter zachowana. Nie scalać rekordów libraries.
- Rewizje public/local/legacy z kompletnym zbiorem kategorii i źródłem każdego przypisania. Puste nadpisanie pozostaje rewizją. Publiczny cache nie tworzy libraries ani projektów.
- Backfill obecnych kategorii jako lokalne rewizje legacy, z zachowaniem mieszanego manual/github/llm. Migracja nie wykonuje sieci i nie publikuje danych.
- Down zachowuje efektywne kategorie dla starej aplikacji, ale usuwa historię rewizji, nadpisania puste, cache i flagi przeglądu; public source zmienia na manual. Wymagany backup przed downgrade.

## 2. Resolver i zapis

Kolejność: lokalna/legacy wersja → lokalny pakiet → publiczny pakiet → unclassified. Wycofany aktywny publiczny wpis nie przywraca historycznych rewizji. Usunięcie lokalnego nadpisania jest audytowane, nie usuwa historii. Author pochodzi z sesji administratora.

Jedna funkcja projekcji zapisuje library_categories. Rewizja, przełączenie head i projekcja są w tej samej transakcji. Wszystkie operacje oraz insert nowej wersji współdzielą blokadę transakcyjną klasyfikacji; początkowo globalną z ograniczeniem oczekiwania w API. Pomiary mogą uzasadnić późniejsze blokady per pakiet. Równoległy wynik starej kolejki nie zastępuje ręcznej korekty.

Usunięcie istniejącego przypisania kategorii strategicznej zachowuje znacznik, ale ustawia requires_review. Zawieszony znacznik nie aktywuje retire ani przeglądu kategorii. Powrót kategorii nie reaktywuje go; architekt potwierdza wybór jawnie przez istniejącą operację oznaczenia.

Publiczny kontrakt cache jest wewnętrznym API store dla późniejszego importera, bez endpointu publikacji. Podpisy, wydania i aktywacja snapshotów należą do B/C.

## 3. Tryb działania i UI

- CLASSIFICATION_MODE=legacy jako domyślne zachowanie, organization tworzy tylko lokalny worker; brak konstrukcji klientów deps.dev/GitHub/OpenRouter, również podczas boot sweep.
- Import projektu i katalogu zachowuje dotychczasowy kontrakt. Nieznane biblioteki kończą needs_manual, niezależnie od sukcesu importu projektu.
- Admin: GET/PUT/DELETE classification przy bibliotece, zakres library/package, uzasadnienie, jawne [] przy wyczyszczeniu. Nowe role nie powstają.
- UI pokazuje pochodzenie, zakres, autora i powód; rozróżnia zapis pustego nadpisania i przywrócenie dziedziczenia. Istniejąca akcja dodania kategorii zapisuje pełną rewizję.

## 4. Weryfikacja

- Test integracyjny migracji na reprezentatywnej bazie v7: mieszane źródła, lokalna kategoria, projekt i standard; round-trip down/up. Osobny test na kopii rzeczywistej bazy wymagany przed produkcją, bez utożsamiania fixture z kopią produkcji.
- Resolver: dwie wersje, warianty purl, późniejszy insert, puste nadpisanie, usunięcie, wycofanie, lokalna kategoria, brak wiedzy, rollback błędnej korekty, konkurencyjna korekta/cache i stary wynik automatyczny.
- Konfiguracja bez klucza, lokalny worker i recovery; role oraz jawne [] w HTTP.
- Frontend: edycja zestawu, zakres i uzasadnienie, rozróżnienie pustego override/restore, błędy.
- Gate: cd backend && go vet ./... && go test ./...
- Gate: cd web && npm run typecheck && npm test && npm run build
- Regresja Playwright uploadu/raportu na lokalnym środowisku według test-stack; osobno odnotować niewykonane weryfikacje.

## Progress

- [x] Szczegółowy plan etapu A i nowy kamień milowy roadmapy.
- [x] 1. Migracja i zachowanie danych (fixture v7 z mieszanymi źródłami, round-trip down/up).
- [x] 2. Resolver, rewizje i spójna projekcja.
- [x] 3. Organization mode, API i UI.
- [x] 4. Weryfikacja automatyczna i regresja.
- [ ] 5. Weryfikacja na kopii rzeczywistej bazy przed wdrożeniem produkcyjnym.

## Wyniki weryfikacji — 2026-11-29

- `cd backend && go vet ./... && go test ./...` — PASS; testy integracyjne uruchomione z rzeczywistymi tymczasowymi kontenerami Postgres, bez pomijania z powodu sandboxa. Końcowy zestaw catalog: 235 s.
- `cd web && npm run typecheck && npm test && npm run build` — PASS; 8 plików / 80 testów, build z prerenderingiem lokalnym.
- `CI=1 CLASSIFICATION_MODE=legacy E2E_PORT=8187 npx playwright test tests/e2e/sbom-upload-report.spec.ts --reporter=line` — PASS; 2 testy wraz z auth setup, Chromium, lokalna baza E2E i mocki deps.dev/GitHub/OpenRouter. Pierwszy start był zablokowany przez wyłączony lokalny Postgres; po uruchomieniu bazy test przeszedł.
- Organization mode: test konfiguracji bez API key, lokalnego worker/sweep oraz rzeczywistego handlera uploadu projektu z cache i nieznanymi bibliotekami — PASS. Cache nie zwiększa inwentarza dashboardu.
- Migracja zweryfikowana na reprezentatywnym fixture v7. Nie wykonano próby na kopii rzeczywistej bazy ani wdrożenia produkcyjnego.
