# Ocena wskazań na aplikacjach Maven

## Cel

Na zgodę użytkownika wykonać cały proponowany etap: 3–5 aplikacji, rzeczywiste SBOM-y, analiza wskazań Shelfmark oraz sprawdzenie kilku z nich w kodzie i konfiguracji. Oddzielić wspólne zastosowania, mylące wskazania oraz brakujące dane wdrożeniowe. Nie udawać potwierdzonych migracji ani oszczędności na podstawie samych nazw kategorii.

## Dobór i metoda

- Trzy projekty: Spring Petclinic (aplikacja web), JHipster Sample App (pełny stos, profil Maven prod), Checkstyle (CLI z rzeczywistym entry point). Różne funkcje, choć dwie aplikacje używają Spring; próbka nie reprezentuje wszystkich organizacji.
- Pełne przypięte SHA, scope compile/runtime bez test/provided/system, oryginalne grafy i BOM-y. Profile i stały czas metadanych generatora jawnie zapisane. Nie kompilujemy zmodyfikowanych aplikacji i nie produkujemy wymyślonych membership.
- Katalog badawczy oparty na dotychczasowym, uzupełniony o główne możliwości bezpośrednio używanych pakietów istotnych dla sygnałów. Pokrycie i niezaklasyfikowane zależności liczone jawnie; brak niezależnego pomiaru trafności automatycznego klasyfikatora.
- Rzeczywisty DT 5.2.2 i Shelfmark: import, staging, aktywacja, pakiety/dryft/scope. Brak standardu nie oznacza zatwierdzonej migracji. Próbne standardy wyłącznie badawcze i oznaczone.
- Dla kilku par/rodzin: przypięte pliki z kodem, aktywne profile i konfiguracje, rola bezpośrednia/przechodnia, czy współpracują lub są wybieranymi backendami. Również brak wskazania w obszarze z niepełnym katalogiem musi pozostać widoczny jako ograniczenie.

## Progress

- [x] Źródła i rzeczywiste SBOM-y trzech aplikacji.
- [x] Klasyfikacje i jawny zakres pokrycia.
- [x] Import oraz pomiary Shelfmark/DT.
- [x] Sprawdzenie wskazań w kodzie/konfiguracji i werdykty.
- [x] Odtwarzalna weryfikacja i raport; backend/web PASS.
- [x] [PR #34](https://github.com/tswierszcz/shelfmark/pull/34) do shape/shelfmark; bieżący wynik automatycznej weryfikacji CI w PR.

## Wynik docelowy

Tabela obserwacji z dowodami i werdyktem: uzasadniony temat do konsolidacji, mylące zestawienie lub wymaga danych. Potwierdzone współistnienie podobnych zastosowań nie jest automatycznie zgodą na migrację. Istniejące wyniki badań bibliotek pozostają niezmienione. Bez produkcyjnego wdrożenia i bez kontaktu z organizacją.
