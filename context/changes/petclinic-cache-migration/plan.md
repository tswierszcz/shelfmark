# Porównawcza migracja cache Petclinic

## Cel i kontrakt

Na zgodę użytkownika kontynuować badanie po zmergowanym PR #35. W tym eksperymencie wybieramy **badawczy**, a nie organizacyjnie zatwierdzony kontrakt: expire-after-write 3600 s, maksimum 1000 wpisów, obiekty przez referencję, jawne czyszczenie całego cache po zmianie danych. Ten kontrakt zmienia oryginalną, nieograniczoną konfigurację Petclinic.

## Metoda

- Te same przypięte źródła Petclinic, trzy warianty: oryginał, Caffeine ze wspólną polityką, Ehcache/JCache ze wspólną polityką. Kod kontrolera, repozytorium i encji pozostaje identyczny. Zapisany patch zmienia tylko POM i konfigurację cache w kopii badawczej.
- Kontrole TTL 1 s i limitu 10 osobno dla obu silników. Odczytać rzeczywistą konfigurację, potwierdzić zachowanie referencji, null, pełnej listy i paginacji, SQL zimny/ciepły/po invalidacji oraz nieaktualność po zewnętrznym zapisie do DB do czasu jawnego czyszczenia.
- Pełny backend i rzeczywisty HTTP JSON. Ograniczony smoke współbieżności: 8 zimnych odczytów oraz 400 ciepłych żądań w 8 klientach. Rejestrować liczbę SQL i błędy oraz czas żądań; brak deklaracji wydajności produkcyjnej lub wygranej na podstawie pojedynczego lokalnego przebiegu.
- Zmierzyć rzeczywistą zmianę pakietów i JAR-ów, koszt patcha i utrzymania. Bez wymuszania identycznego classpath z oryginalnym BOM-em po jawnej migracji.
- Osobny raport i wyniki, bez nadpisywania historycznego badania runtime, PR do shape/shelfmark i CI.

## Progress

- [x] Odtwarzalny patch i trzy warianty.
- [x] Regresja funkcji i wspólny kontrakt.
- [x] Kontrole TTL/pojemności i smoke współbieżności.
- [x] Zmiana inwentarza, raport i ograniczenia.
- [x] Lokalna weryfikacja i materiały PR; bieżący status CI w PR.
