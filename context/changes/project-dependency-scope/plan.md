# Zakres komponentu w kontekście projektu

## Cel

Zachować jawny CycloneDX component.scope w membership projektu, aby opcjonalny backend HTTP nie wyglądał w raporcie jak bezwarunkowa rekomendacja migracji. Zgoda użytkownika: wdrożenie po rozdzieleniu pakietów i wersji.

## Decyzje

- Nowa para migracji 0012: `project_libraries.dependency_scope` oraz `scope_evidence`. Stare membership otrzymują unknown/legacy, bez zgadywania. Ta sama biblioteka może mieć różny zakres w różnych projektach.
- Wartości jawne: required, optional, excluded z evidence explicit. Brak danych: unknown/missing; nieznana wartość: unknown/unrecognized; rozbieżne lub niepełne duplikaty kanonicznego PURL: unknown/ambiguous. Agregacja jest niezależna od kolejności i od direct/transitive.
- Brak scope nie staje się w Shelfmark deklaracją required, mimo domyślnej interpretacji sugerowanej przez specyfikację. Raport ma zachować różnicę między jawną informacją a założeniem konsumenta, szczególnie po przetwarzaniu przez inne narzędzia.
- Ręczny upload i DT używają tego samego parsera/importu. Zakres i dowód wchodzą do kanonicznego digestu. Powtórny import zastępuje membership atomowo; brak/zmiana scope nie zachowuje starej deklaracji.
- API raportu dodaje dependency_scope i scope_evidence. UI pokazuje zakres źródłowy, opcjonalne/wykluczone pozostają widoczne, przy kandydacie do zastąpienia najpierw sprawdza się użycie. Nie zmieniamy klasyfikacji, standardów, ról ani automatycznie nie odrzucamy komponentów optional/excluded.

## Progress

- [x] Sprawdzenie DT 5.2.2: 40/40 zakresów zachowanych, w tym 28 optional i 12 required; zapis wejście/eksport z rzeczywistych trzech projektów.
- [x] Migracja, parser, atomowy import i kontrakt raportu.
- [x] UI zakresu i warunkowych wskazań.
- [x] Testy parsera, per-project storage, reimportu, migracji i UI.
- [x] Rzeczywisty pilotaż DT, upload i przeglądarka; pełne bramki oraz zapis wyniku.

## Weryfikacja

Parser: explicit/missing/invalid, zagnieżdżone komponenty i duplikaty, kolejność i digest. Postgres: różne zakresy tego samego PURL w dwóch projektach, odświeżenie/brak scope, down/up 0012 bez utraty bibliotek/membership/standardów. Kontrakt API i UI: wartości nie-null, neutralne oznaczenia optional, nadal widoczne excluded i unknown. Rzeczywisty DT 5.2.2 i trzy przypięte BOM-y, produkcyjny SPA i Playwright. Zapis audytu jest dowodem dla tej wersji, nie gwarancją dla każdego DT.

## Wynik — 2026-12-01

- `go vet ./... && go test ./...` — PASS, catalog 292,886 s, rzeczywiste tymczasowe Postgresy. Pierwsze uruchomienie pełnej bramki zostało przerwane sygnałem 143 bez końcowego wyniku; ponowienie z logiem zakończyło się pomyślnie. W nowym teście kontraktu poprawiono listę dozwolonych nullable pól o istniejące `is_direct` dla nieznanej roli; scope pozostaje nie-null.
- `npm run typecheck && npm test` — PASS, 100 testów / 10 plików, w tym 17 testów raportu. Po obejrzeniu pierwszego podglądu poprawiono łamanie PURL i szerokości tabeli; web gate ponowiono — PASS.
- `python3 tools/open-source-portfolio/run.py --verify-package-signals --verify-scope --browser` — PASS, 10 scenariuszy, trzy oryginalne SBOM-y, rzeczywisty DT 5.2.2 i binaria. Potwierdzono 40/40 zakresów, per-project manual controls, 1 hotspot / 3 grupy wersji, powtórne importy oraz restart bez centrali. Produkcyjny build i 2 testy Playwright — PASS, końcowy przebieg 4,3 s; screenshot obejrzany. Procesy i kontenery pilotażu posprzątane.
- `git diff --check` i składnia Python — PASS.

Metryki: [pilot-results.json](pilot-results.json); osobny audyt [dt-scope-audit.json](dt-scope-audit.json); [opis zachowania i rollout](report.md). Końcowe artefakty prywatne: `/tmp/shelfmark-public-source-study-7auxqiot/`. Downgrade 0012 traci tylko nowe metadane; przetestowany na lokalnym fixture, bez migracji/deploy produkcji.
