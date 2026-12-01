# Redundancja pakietów i dryft wersji

## Cel

Usunąć szum wykazany w badaniu open-source-portfolio: trzy z czterech hotspotów dotyczyły wyłącznie różnych wersji jednego pakietu. Pokazać osobno bezpośrednio używane pakiety występujące w wielu wersjach i projekty dla każdej wersji.

## Decyzje

- Hotspot wymaga co najmniej dwóch odrębnych `packages.id` w tej samej kategorii. Nowe `package_count` jest liczbą pakietów; istniejące `library_count` pozostaje liczbą wersjonowanych rekordów dla zgodności API. Sortowanie/top 5 i licznik nieprzejrzanych kategorii używają pakietów.
- Dryft wersji dotyczy zależności direct z potwierdzonym grafem. Transitive, unknown, legacy-assumed, cache-only i dawne membership nie tworzą dryftu. Nie wymaga klasyfikacji kategorii. PURL jest parsowany biblioteką packageurl-go: qualifiers/subpath nie tworzą kolejnej wersji, pustych wersji nie traktujemy jako konkretnej wersji. Brak porównania semver i rekomendacji „najnowszej”.
- Dashboard zwraca top 5 pakietów z dryftem, pełny licznik takich pakietów, listy jawnych wersji i projektów. Wszystkie dane pochodzą z istniejącej transakcji Repeatable Read. Listy zawsze `[]`.
- Zapis strategiczny pozostaje wersjonowany. Raport nie flaguje innej wersji tego samego pakietu jako kandydata do zastąpienia. Wersja ta nie dostaje automatycznie statusu strategicznego; standardu nie kopiujemy. Inny pakiet w tej samej kategorii nadal może być kandydatem. Zachować zawieszone/wycofane standardy i lokalne klasyfikacje.
- UI dashboardu pokazuje pakiety w hotspotach oraz osobną sekcję Version drift z powiązaniem wersji i projektów. Linki do raportów tylko dla ról z dostępem. Tokeny motywu i istniejące komponenty. Bez migracji schematu i bez zmiany kontekstu optional (osobny zakres).

## Progress

- [x] Backend: liczenie pakietów, dryft wersji i kandydaci raportu.
- [x] UI i kontrakt klienta.
- [x] Regresje tożsamości/wersji, kwalifikatorów, ról zależności, standardów, pustych list i limitów.
- [x] Ponowny pilotaż 3 rzeczywistych projektów: 1 hotspot HTTP, 3 oddzielne pakiety z dryftem.
- [x] Bramki backend/web, przeglądarkowy przepływ i zapis wyników.

## Weryfikacja

Testy PostgreSQL sprawdzające jeden pakiet w kilku wersjach, dwa pakiety z wieloma wersjami, qualifiers, brak wersji, direct/transitive/unknown/cache-only i zmianę składu projektu. Raport: brak retire dla wersji strategicznego pakietu, nadal retire dla alternatywnego pakietu, bez automatycznego strategic. UI: osobne sekcje i puste/null listy. Pełne bramki Go/web oraz rzeczywisty pilotaż DT z zachowanymi oryginalnymi fixtures i porównaniem do raportu badania. Historycznych wyników badania nie nadpisujemy.

## Wynik — 2026-12-01

- `go vet ./... && go test ./...` — PASS; catalog 232,849 s, rzeczywiste tymczasowe Postgresy. Wcześniejsze testy celowane dashboardu/raportu — PASS, 26,384 s.
- `npm run typecheck && npm test` — PASS, 10 plików / 93 testy. Osobne 15 testów dashboardu obejmuje różnicę package_count/library_count, projekty wersji, linki według roli i null listy.
- `python3 tools/open-source-portfolio/run.py --verify-package-signals --browser` — PASS, 8 scenariuszy, rzeczywisty DT 5.2.2 i binaria katalogu/organizacji, produkcyjny build SPA oraz Playwright 1 test / 2,4 s. Jeden hotspot HTTP (3 pakiety), trzy grupy dryftu, raport z linku projektu, brak linków raportowych admina, powtórne importy i restart przy wyłączonej centrali. Kontenery posprzątane.
- `git diff --check` i składnia Python — PASS.

Wyniki: [pilot-results.json](pilot-results.json), [opis rezultatu](report.md). Screenshot dashboardu oraz pozostałe prywatne artefakty: `/tmp/shelfmark-public-source-study-y_jvrxa8/`. Brak zmian schematu, zapisanych standardów i oryginalnych BOM-ów. Optionality komponentów pozostaje kolejnym zakresem.
