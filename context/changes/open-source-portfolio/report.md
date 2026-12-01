# Shelfmark na rzeczywistych projektach Maven — 2026-12-01

Przepływ importu i lokalnej wiedzy działa na trzech rzeczywistych projektach: **6 scenariuszy PASS**, 34 sklasyfikowane pakiety i 40 wystąpień w projektach. Ocena użyteczności ujawniła jednak istotny szum: trzy z czterech sygnałów dashboardu wynikają z różnych wersji tych samych pakietów. Pozostały obszar HTTP jest uzasadnionym tematem do przeglądu konkretnego wdrożenia, a nie potwierdzoną zgodą na migrację.

## Dane i sposób pomiaru

| Projekt | Przypięte wydanie | Komponenty | Direct | Transitive | Unknown |
| --- | --- | ---: | ---: | ---: | ---: |
| Apache Commons Configuration | 2.15.1 | 22 | 17 | 5 | 0 |
| Apache Commons VFS, moduł commons-vfs2 | 2.10.0 | 15 | 11 | 4 | 0 |
| Apache Commons DBCP | 2.14.0 | 3 | 3 | 0 | 0 |
| Łącznie | | 40 | 31 | 9 | 0 |

SBOM-y powstały z niezmienionych POM-ów przypiętych do pełnych commitów upstream. Generator CycloneDX Maven 2.9.1 użył zakresów compile/runtime, bez test/provided/system; metadane wyników potwierdzają te ustawienia. Nie dopisywano bibliotek ani krawędzi grafu. Dwa uruchomienia kolektora dały identyczne archiwa źródeł i bajty SBOM-ów w użytym środowisku: Maven 3.9.16, OpenJDK 25.0.5, Python 3.14. [Manifest źródeł i digestów](../../../tools/open-source-portfolio/manifest.json), [zapis porównania](reproducibility.json).

40 wystąpień oznacza 34 różne tożsamości pakietów i 39 wersjonowanych rekordów bibliotek. Wśród wystąpień 28 ma źródłowy zakres optional, a 12 required. Te liczby opisują deklaracje bibliotek, nie skład wdrożonej aplikacji. Dokumentacja Configuration wyjaśnia, że wymagane w runtime zależności zależą od używanych części biblioteki. [Apache Commons Configuration — zależności](https://commons.apache.org/proper/commons-configuration/dependencies.html).

## Klasyfikacja i odbiór techniczny

Przygotowano 34 klasyfikacje z dokumentacją pierwotną i 28 głównymi możliwościami. Katalog badawczy był podpisany i aktywowany tylko w nowej, odizolowanej bazie; nie zmieniono istniejącego publicznego seeda ani produkcji. Kategorie badania mają osobne klucze `public:study-*`. [Klasyfikacje i źródła](../../../tools/open-source-portfolio/classifications.json).

Rzeczywiste binaria Shelfmark / Catalog Server i DT 5.2.2 potwierdziły:

- 40 wystąpień zaimportowanych z oryginalnych SBOM-ów; bez katalogu pokrycie 0/40.
- Staging bez zmiany raportów; po aktywacji pokrycie 40/40 wystąpień i 34/34 pakietów.
- Brak kandydatów do wycofania przed wyborem próbnego standardu.
- Stabilny skład i politykę po ponownych importach.
- Zachowanie raportów po restarcie i ponownym imporcie przy wyłączonej centrali; brak nowego ruchu do niej podczas tego importu.
- Brak tymczasowych haseł, klucza DT i tokenu katalogu w logach.

Pokrycie dotyczy dokładnie pakietów, na których przygotowano ręczny katalog. **Nie jest pomiarem trafności automatycznego klasyfikatora na nowych bibliotekach.** Kategorie opisują główną możliwość, nie wszystkie funkcje API.

## Ocena czterech sygnałów dashboardu

| Obszar | Co faktycznie występuje bezpośrednio | Ocena |
| --- | --- | --- |
| HTTP client | Commons HttpClient 3, HttpClient 4 i HttpClient 5 w VFS | Wspólna możliwość, ale opcjonalne backendy różnych generacji. Przegląd wdrożenia, bez zatwierdzonej migracji. |
| Logging API and facade | Commons Logging 1.3.4, 1.3.5 i 1.3.6 | Jeden pakiet w trzech wersjach. Dryft wersji, nie trzy alternatywne biblioteki. |
| Java language utilities | Commons Lang 3.17.0 i 3.20.0 | Jeden pakiet w dwóch wersjach. |
| Stream and file utilities | Commons IO 2.18.0 i 2.22.0 | Jeden pakiet w dwóch wersjach. |

Jest to opis tych czterech obserwacji, a nie oszacowanie statystycznej precyzji produktu. Dashboard zlicza tu wersjonowane `library_id`, mimo dostępności kanonicznej tożsamości pakietu. To powoduje trzy sygnały, które w raporcie redundancji funkcjonalnej należy oddzielić jako dryft wersji. [Wyniki i diagnostyka pakiet/wersje](results.json).

Badawcze wybranie HttpClient 5 jako standardu daje dwie flagi w VFS: Commons HttpClient 3 i HttpClient 4. Obie zależności są optional. W przypiętym kodzie VFS widać osobne schematy `http3/http3s`, `http4/http4s` i `http5/http5s`, zależne od dostępności klas. To zamierzone wsparcie kompatybilności. Usunięcie backendów z biblioteki upstream ograniczyłoby jej możliwości. Nasza ocena: **sprawdzić schematy używane przez konkretną aplikację i dopiero wtedy rozważyć wykluczenia w jej pakowaniu**. Nie wykonano migracji źródeł ani testów zgodności aplikacji. [Przypięta rejestracja providerów VFS](https://github.com/apache/commons-vfs/blob/685b3b723a83e56034391350ea1a02231411142f/commons-vfs2/src/main/resources/org/apache/commons/vfs2/impl/providers.xml).

Propozycję standardu SLF4J wykluczono z końcowego przebiegu, bo w tym portfolio występuje tylko przechodnio. Wstępny przebieg z taką hipotetyczną polityką dał również trzy flagi Commons Logging; nie są traktowane jako wynik końcowej oceny. Commons Logging i SLF4J abstrahują nad implementacjami logowania, a sama obecność różnych API w zależnościach nie dowodzi możliwości usunięcia jednego z nich. [Commons Logging](https://commons.apache.org/proper/commons-logging/), [SLF4J](https://www.slf4j.org/manual.html).

Celowo rozdzielono współpracujące moduły Jacksona oraz API, implementację i bridge Log4j. Dzięki tym przypisaniom nie tworzą jednego obszaru pozornej zamienności. To skutek przeglądu i konstrukcji taksonomii, nie dowód automatycznego rozumowania o kompatybilności. [Jackson Databind](https://github.com/FasterXML/jackson-databind), [komponenty Log4j](https://logging.apache.org/log4j/2.x/components.html).

## Wniosek i następny zakres

Badanie znalazło **jeden obszar do warunkowego przeglądu i zero potwierdzonych migracji**. Nie stwierdzamy oszczędności ani przydatności dla rzeczywistej organizacji. Wszystkie wejścia są pokrewnymi projektami bibliotecznymi Apache Commons, więc nie reprezentują różnorodnego portfolio aplikacji.

Najbliższy zakres powinien poprawić jakość sygnału: liczyć odrębne pakiety w obszarach redundancji funkcjonalnej i pokazywać dryft wersji osobno. Następnie należy zachować i prezentować opcjonalność źródłowych komponentów przy imporcie i raporcie. W tym badaniu `source_scope` został dołączony przez narzędzie z oryginalnego SBOM-u; nie jest nowym polem API Shelfmark. Nie poprawiano algorytmu podczas pomiaru, aby nie ukryć zaobserwowanych ograniczeń.

Odtworzenie i wymagania: [README](../../../tools/open-source-portfolio/README.md). Pełny przegląd: [review.json](../../../tools/open-source-portfolio/review.json). Końcowy przebieg: `/tmp/shelfmark-public-source-study-jsitht1f/`, wcześniejszy eksploracyjny: `/tmp/shelfmark-public-source-study-fijh8gi0/`. Kontenery i procesy obu przebiegów zostały usunięte. Pierwszą próbę kolektora poprawiono po odkryciu, że konfiguracja Apache narzuca własną nazwę pliku BOM. Po zmianie powtórzono pobranie i generowanie, a następnie sprawdzono ich powtarzalność. Kod aplikacji i migracje pozostają bez zmian.
