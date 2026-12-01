# Wynik: redundancja pakietów i dryft wersji

Dashboard rozdziela teraz wspólne możliwości **różnych pakietów** od obecności **różnych wersji tego samego pakietu**. Na tych samych trzech rzeczywistych projektach Maven znika szum pokazany przez wcześniejsze badanie, bez zmieniania ich BOM-ów lub klasyfikacji.

| Pomiar na Commons Configuration / VFS / DBCP | Przed zmianą | Po zmianie |
| --- | ---: | ---: |
| Hotspoty funkcjonalne | 4 | 1 — HTTP client, 3 pakiety |
| Pakiety z dryftem w osobnej sekcji | brak sekcji | 3 |
| Biblioteki zapisane w inwentarzu | 39 | 39 |
| Wystąpienia w projektach | 40 | 40 |
| Sklasyfikowane pakiety | 34/34 | 34/34 |

Dryft obejmuje Commons Logging w trzech wersjach oraz Commons IO i Commons Lang w dwóch wersjach. Każda wersja ma listę projektów, które korzystają z niej bezpośrednio. Architekt i viewer mogą przejść do raportu projektu; admin widzi nazwy projektów bez linków do niedostępnych raportów.

## Zachowanie i kontrakt

Hotspot wymaga dwóch odrębnych kanonicznych `packages.id` w kategorii i pokazuje `package_count`. Istniejące `library_count` zachowuje znaczenie liczby wersjonowanych rekordów dla zgodności z klientami. Licznik nieprzejrzanych kategorii i kolejność hotspotów używają liczby pakietów. Zmiana nie zależy od podobieństwa nazw bibliotek.

`GET /api/dashboard` otrzymuje `version_drift` oraz `version_drift_packages`. Lista zawiera do pięciu pakietów, według liczby jawnych wersji malejąco i klucza pakietu; pełny licznik nie jest przycinany. Każdy wpis zawiera klucz/nazwę/ekosystem pakietu, liczbę projektów i wersje z projektami. Wersje są tekstowymi identyfikatorami, bez semantycznego rankingu lub wskazania „najnowszej”. Te same wersje z różnymi qualifiers/subpaths łączą się; brak wersji nie udaje kolejnej wersji.

Źródłem obu sekcji są bieżące, bezpośrednie zależności z potwierdzonym grafem. Same rekordy katalogu, historia usuniętych membership, zależności przechodnie, unknown i legacy-assumed nie tworzą dryftu. Dryft nie wymaga kategorii i może istnieć bez klasyfikacji. Cały dashboard nadal korzysta z jednego snapshotu Repeatable Read. Puste listy, również zagnieżdżone, są `[]`.

W raporcie projektu standard nadal wskazuje wybraną wersję. Inna wersja tego samego pakietu nie dostaje automatycznie flagi Strategic, ale nie jest też kandydatem do funkcjonalnego zastąpienia tylko dlatego, że różni się wersją. Alternatywny pakiet może nadal dostać Retire candidate. Zawieszone i wycofane standardy nie działają jako aktywna preferencja. Nie zmieniono istniejących zapisów standardów, ich limitów ani schematu bazy.

## Weryfikacja i granice

Pełna bramka backendu — PASS, wraz z testami tożsamości pakietu, wersji percent-encoded, qualifiers/subpaths, braku wersji, pochodzenia ról, bieżącego składu i limitu top 5. Regresja raportu potwierdza brak Retire dla innej wersji wybranego pakietu, zachowanie Retire dla alternatywy i brak automatycznego Strategic. Testy obejmują zawieszenie, ponowne potwierdzenie i wycofanie standardu.

Web typecheck i Vitest — PASS, 93 testy. Produkcyjny build i Playwright — PASS, 1 test / 2,4 s na działających serwerach: osobne sekcje, mapowanie wersji na projekty, przejście do raportu i brak niedostępnych linków admina. Screenshot został obejrzany. Cały pilotaż: 8 scenariuszy PASS, [zapis metryk](pilot-results.json). Odtworzenie: `python3 tools/open-source-portfolio/run.py --verify-package-signals --browser`. Historyczne wyniki wcześniejszego badania pozostają w swoim katalogu.

Kontekst optional pozostaje ograniczeniem: dwa starsze backendy HTTP w VFS nadal są tylko warunkowymi tematami do przeglądu konkretnego wdrożenia. Nie deklarujemy potwierdzonej migracji, zgodności kodu ani oszczędności. Nowe zestawienie wersji również nie dowodzi, że można je bezpiecznie ujednolicić. Produkcji nie zmieniono.
