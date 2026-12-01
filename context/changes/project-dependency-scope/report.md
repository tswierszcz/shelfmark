# Zakres zależności w raporcie projektu

Shelfmark zachowuje teraz jawny zakres komponentu z CycloneDX w użyciu konkretnej biblioteki przez konkretny projekt. Ta sama biblioteka może być optional w projekcie A i required w projekcie B bez zmiany jej globalnej tożsamości, klasyfikacji lub standardów.

## Obserwacja rzeczywistego DT

Audyt oryginalnych SBOM-ów Apache Commons Configuration, VFS i DBCP przez rzeczywisty DT 5.2.2 wykazał zachowanie **40/40 zakresów: 28 optional i 12 required**. [Zapis porównań wejście/eksport](dt-scope-audit.json). Oryginalny eksport VFS stanowi też fixture testu Go `TestDependencyTrack522RetainsScope`. To obserwacja tej wersji i tych danych, a nie deklaracja zgodności każdego środowiska DT.

Specyfikacja CycloneDX sugeruje przy braku pola domyślną interpretację required. Shelfmark celowo zachowuje brak jako unknown/missing, aby odróżnić jawną deklarację od założenia konsumenta lub informacji utraconej przez narzędzie pośrednie. Nie próbujemy odtworzyć brakującej opcjonalności z nazw bibliotek czy taksonomii. [CycloneDX 1.5 JSON — scope](https://cyclonedx.org/docs/1.5/json/).

## Dane i API

Migracja `0012_project_dependency_scope` dodaje do `project_libraries` pola `dependency_scope` i `scope_evidence`. Stare membership mają unknown/legacy; nie są automatycznie uznawane za required. Constraint dopuszcza tylko spójne pary wartości i dowodu:

| Dane komponentu | dependency_scope | scope_evidence |
| --- | --- | --- |
| Jawne required / optional / excluded | ta sama wartość | explicit |
| Brak lub null | unknown | missing |
| Nierozpoznana wartość tekstowa | unknown | unrecognized |
| Rozbieżne lub częściowo brakujące wpisy tego samego kanonicznego PURL | unknown | ambiguous |
| Zapis sprzed przechowywania zakresu | unknown | legacy |

Parser zachowuje zakres niezależnie od roli direct/transitive/unknown. Zagnieżdżone komponenty i powtarzające się PURL są obsługiwane; zgoda duplikatów nie zwiększa liczby bibliotek, a niezgodność jest zachowawczo nieznana. Agregacja nie zależy od kolejności. Brak lub błędna wartość scope nie usuwa wspieranej biblioteki z inwentarza.

Zakres i dowód wchodzą do kanonicznego digestu parsera v2-scope. Import projektu zastępuje membership i zakres w jednej transakcji; brak nowej deklaracji nie pozostawia starej optional/required. Nieprawidłowa para wartości i dowodu wycofuje transakcję. Ręczny upload i worker DT używają tego samego parsera/importu. `GET /api/projects/{id}/report` dodaje dwa nie-null pola do każdej biblioteki; zakres nie pojawia się jako globalna właściwość katalogu.

## Interfejs i znaczenie wskazań

Raport ma kolumnę Scope (reported). Optional i Excluded pozostają widoczne z neutralnym oznaczeniem i wskazaniem Check use. Jeśli taki komponent jest kandydatem funkcjonalnym, UI pokazuje Conditional candidate i Check use first. Required oznacza deklarację źródła, nie dowód użycia we wdrożeniu. Unknown pokazuje przyczynę braku pewnej informacji. Długie PURL-e są łamane, aby kolumna decyzji była widoczna na standardowym ekranie; na małych ekranach tabela przewija się poziomo.

Backendowe `retire_candidate` nadal opisuje relację możliwości i standardu. Nie jest zgodą na migrację, a scope nie jest filtrem automatycznie usuwającym komponent. Taksonomia, zapisane decyzje, liczenie pakietów i dryft wersji zachowują dotychczasowe reguły. Dwa starsze klienty HTTP w VFS nadal są tylko warunkowymi tematami do przeglądu konkretnego wdrożenia.

## Wdrożenie i rollback

Po zastosowaniu nowej migracji istniejące projekty pokażą unknown/legacy do ponownego importu. Następny upload lub sync zapisze zakres dostępny w źródle. Nowa wersja digestu może wymagać ponownego uzyskania potwierdzenia pustego importu; dawny token nie powinien akceptować innej interpretacji danych.

Down 0012 usuwa tylko nowe metadane zakresu; zachowuje biblioteki, membership, klasyfikacje i decyzje strategiczne. Odtworzenie up nada im ponownie unknown/legacy. Rollback wymaga zatrzymania wersji kodu czytającej nowe kolumny i skoordynowania wersji aplikacji z migracją zgodnie z runbookiem. Nie wykonywano wdrożenia ani migracji produkcji; test down/up korzysta z przygotowanej lokalnej bazy, nie z kopii rzeczywistej organizacji.

## Odbiór

Pełna bramka backendu — PASS, catalog 292,886 s. Testy obejmują parser/digest, duplikaty i zagnieżdżenia, różne zakresy tego samego library ID w dwóch projektach, zmianę/brak zakresu przy reimporcie, rollback błędnej pary wartości/dowodu i down/up 0012 z zachowaniem inwentarza oraz strategic marks. Scope nie zastępuje nieznanej roli direct/transitive. Test kontraktu odtwarza też 10 optional i 5 required z niezmienionego eksportu VFS otrzymanego od DT 5.2.2.

Web typecheck i Vitest — PASS, 100 testów. Końcowy pilotaż ma 10 scenariuszy PASS; produkcyjny build i Playwright — 2 testy PASS, 4,3 s. Potwierdzono zachowanie zakresów wejście → DT → API, warunkowe etykiety obu starszych HTTP providerów, ręczne deklaracje kontrolne required → missing → excluded bez wpływu na projekt DT, stabilny reimport oraz restart bez centrali. Projekt kontrolny usunięto przed pomiarem portfolio; nie zmieniono oryginalnych SBOM-ów. [Metryki i obserwacje API](pilot-results.json).

Odtworzenie: `python3 tools/open-source-portfolio/run.py --verify-package-signals --verify-scope --browser`. Screenshot po poprawieniu tabeli został obejrzany: `/tmp/shelfmark-public-source-study-7auxqiot/optional-scope-report.png`. Pozostało 40 wystąpień / 39 rekordów / 34 pakiety oraz 1 hotspot HTTP i 3 grupy dryftu; zmiana dodaje kontekst wskazań, nie deklaruje dodatkowych potwierdzonych migracji.
