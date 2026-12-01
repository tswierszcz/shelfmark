# Pilotaż na projektach Maven open source

## Cel

Sprawdzić pokrycie i użyteczność raportów na rzeczywistych zależnościach, po ukończonej symulacji fikcyjnej organizacji. Zgoda użytkownika: kontynuacja propozycji 3–5 projektów Maven i 30–50 klasyfikacji opartych na dokumentacji. Bez wdrożenia produkcyjnego.

## Zakres

- Trzy przypięte wydania Apache Commons: Configuration, VFS i DBCP; pełne SHA źródeł, digest archiwum i oryginalnego SBOM-u.
- CycloneDX Maven plugin 2.9.1, JSON 1.5, zakres compile/runtime bez test/provided/system. Opcjonalność i brak analizy faktycznego użycia są ograniczeniem danych.
- Katalog badawczy 30–50 pakietów z konkretnymi możliwościami i źródłami pierwotnymi. Przegląd dotyczy wyłącznie odizolowanego badania; nie zatwierdza istniejącego produkcyjnego seeda.
- Rzeczywisty DT 5.2.2 → Organization Server, podpisany katalog, staging/aktywacja i raporty. Zachować wygenerowane BOM-y jako fixtures; nie dopisywać do nich wymyślonych bibliotek.
- Wyniki: pokrycie po unikalnych pakietach i wystąpieniach, role direct/transitive/unknown, obszary podobnych możliwości, przegląd potencjalnie mylących porównań. Brak wskazań jest poprawnym wynikiem.
- Nie traktować wersji tego samego pakietu, API i implementacji, zależności przechodnich ani opcjonalnych backendów jako udowodnionej zamienności. Nie deklarować oszczędności, kompatybilności kodu ani adopcji przez organizację.

## Progress

- [x] Źródła i rzeczywiste SBOM-y z provenance — trzy źródła, dwie identyczne kolekcje bajtów.
- [x] Przegląd 30–50 klasyfikacji i źródeł — 34 pakiety, 28 głównych możliwości.
- [x] Import DT, aktywacja wiedzy i pomiary — rzeczywisty DT 5.2.2, 6 scenariuszy PASS.
- [x] Ocena wskazań oraz raport z ograniczeniami — jeden warunkowy obszar HTTP, trzy sygnały dryftu wersji, zero potwierdzonych migracji.

## Weryfikacja

Odtworzenie generatora, rzeczywisty pilotaż przez API i worker, digest fixtures, sprawdzenie składni narzędzi i `git diff --check`. Jeśli kod aplikacji nie wymaga zmian, pełne bramki backend/web wykona standardowe CI PR. Osobno opisać pomyślność przepływu i ocenę użyteczności; nie zastępować tej drugiej samym wynikiem PASS.

## Wynik — 2026-12-01

Końcowy `python3 tools/open-source-portfolio/run.py` — PASS, 6 scenariuszy, pełne binaria i DT, tymczasowe Postgresy posprzątane. Wcześniejszy przebieg służył również ocenie hipotetycznej polityki SLF4J; po stwierdzeniu wyłącznie przechodniej roli pakietu wykluczono go ze standardów i powtórzono pełny przebieg. `collect.py` — dwa identyczne komplety po uwzględnieniu własnej nazwy pliku narzuconej przez konfigurację upstream. Składnia skryptów Python i `git diff --check` — PASS. [Raport](report.md), [wyniki](results.json), [porównanie digestów](reproducibility.json).

Następny proponowany wycinek: odrębne pakiety zamiast wersjonowanych bibliotek jako podstawa hotspotów; opcjonalność komponentów jako późniejszy kontekst rekomendacji. Ocena rzeczywistej organizacji pozostaje osobnym odbiorem. Bez zmian produkcji.
