# Symulacja organizacji Northstar Commerce

Scenariusz zastępuje brak portfolio organizacji na potrzeby sprawdzenia przepływu decyzji. Firma, biblioteki, ich możliwości i uzgodnienia architekta są fikcyjne. Wykonanie korzysta z rzeczywistych procesów Shelfmark, Catalog Server i DT 5.2.2. Zespoły są metadanymi scenariusza i nazw projektów; nie są nowym modelem uprawnień w aplikacji.

## Portfolio i zadania do przeglądu

| Zespół | Usługa | Sytuacja przed przeglądem |
| --- | --- | --- |
| Commerce | checkout | Dwa bezpośrednie klienty HTTP; jeden jest już przyszłym standardem. |
| Commerce | cart | Używa przyszłego standardu HTTP; brak działania do migracji. |
| Finance | payments | Standardowy HTTP, strumieniowy JSON i prywatny SDK bez klasyfikacji. |
| Finance | billing | Starszy klient HTTP i strumieniowy JSON. |
| Operations | warehouse | Starszy klient HTTP bezpośrednio, przyszły standard jako zależność przechodnia. |
| Data | analytics | Eksport bez grafu; cztery biblioteki mają rolę unknown. |

Początkowy skład to 24 wystąpienia bibliotek w projektach i 7 unikalnych bibliotek. Publiczny katalog zawiera wiedzę o 7 fikcyjnych pakietach; jeden z nich nie występuje w projektach. Prywatny `ledger-sdk` nie ma publicznej klasyfikacji. Pokrycie liczymy po wystąpieniach w projektach, a nie po unikalnych pakietach.

## Przebieg decyzji

1. Import DT nie daje klasyfikacji bez aktywnej wiedzy. Aktywacja przygotowanego katalogu klasyfikuje 23 z 24 wystąpień i ujawnia dwa obszary do przeglądu: klientów HTTP i przetwarzanie JSON. Przed decyzją o standardzie raport nie wskazuje kandydatów do wycofania.
2. Architekt wybiera `http-core` jako standard. Raport wskazuje `http-classic` w checkout, billing i warehouse. W tym scenariuszu zamienność HTTP jest jawnym założeniem. Samo przypisanie do jednej kategorii nie dowodzi zamienności bibliotek.
3. Przegląd JSON ujawnia, że `json-stream` realizuje odrębne wymaganie strumieniowania. Lokalna korekta pakietu przenosi go z szerokiej kategorii JSON do JSON streaming. Mylący obszar do konsolidacji znika. Nowe publiczne wydanie katalogu zachowuje tę lokalną decyzję.
4. Zmiany trzech BOM-ów reprezentują ukończone hipotetyczne migracje kodu. W checkout usuwamy drugi klient HTTP; w billing zastępujemy starszy standardowym; w warehouse standard przechodzi z zależności przechodniej do bezpośredniej i znika starszy klient. Aktualizacje przechodzą przez rzeczywisty DT i worker Shelfmark przy wyłączonej centrali.

Fasada i provider logowania mają osobne kategorie, bo współpracują. Nie tworzą sygnału redundancji. Analytics bez grafu nie otrzymuje flag wycofania, nawet gdy używa pakietu objętego decyzją HTTP. Brak danych nie jest zgodą na migrację.

## Interpretacja i granice

Pełny przebieg z 2026-12-01: **6 scenariuszy PASS**, z nowymi bazami i rzeczywistymi procesami. Pierwszą próbę przerwała błędna oczekiwana liczba wystąpień po migracji w skrypcie; poprawiono ją i powtórzono całość. Kontenery oraz procesy usunięto po teście. Składnia skryptów Python i `git diff --check` — PASS.

| Etap | Pokrycie wystąpień | Obszary redundancji | Projekty z kandydatem do wycofania |
| --- | ---: | ---: | ---: |
| Import bez katalogu | 0/24 | 0 | 0 |
| Aktywacja wiedzy | 23/24 | 2 | 0 |
| Wybór standardu HTTP | 23/24 | 2 | 3 |
| Doprecyzowanie JSON | 23/24 | 1 | 3 |
| Symulowane migracje | 21/22 | 0 | 0 |

We wszystkich etapach pozostają cztery nieznane role zależności w analytics. Historyczny inwentarz ma nadal 7 bibliotek. Prywatne SDK pozostaje niezaklasyfikowane. Brak obszarów redundancji w ostatnim kroku nie oznacza zakończenia tych zadań.

Symulacja pozwala ocenić, czy istnieje zrozumiały tok pracy: inwentarz → wiedza → przegląd możliwości → standard → lista usług do sprawdzenia → odświeżony skład. Trzy działania HTTP są wynikiem scenariusza, a nie potwierdzonymi oszczędnościami. Wymiana wpisu w BOM nie sprawdza kompilacji, zgodności API ani testów aplikacji.

Wysokie pokrycie pochodzi z ręcznie przygotowanej fikcyjnej wiedzy; nie jest pomiarem jakości automatycznej klasyfikacji. Doprecyzowanie JSON pokazuje znaczenie przeglądu kategorii, ale nie wyznacza statystycznej precyzji systemu. Dane nie mierzą czasu pracy zespołów, realnej adopcji ani kosztu zmian.

Po symulacji nadal wymagają pracy: graf analytics, klasyfikacja prywatnego SDK i ewentualne potwierdzenie zgodności klientów HTTP. Historyczne biblioteki pozostają w inwentarzu; znika sygnał redundancji bezpośrednich zależności. Nie deklarujemy usunięcia wszystkich wystąpień starszego klienta: analytics nadal ma rolę unknown.

Odtworzenie: `python3 tools/dependency-track/organization_pilot.py`. Definicja portfolio: [organization.json](../../../tools/dependency-track/organization.json). Zapis wyników: [organization-simulation-results.json](organization-simulation-results.json). Odbiór rzeczywistej organizacji i wdrożenie produkcyjne pozostają odrębnymi krokami.
