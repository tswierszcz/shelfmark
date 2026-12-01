# Cache w uruchomionych aplikacjach

## Cel

Po badaniu Maven użytkownik zaakceptował następny etap: uruchomić przypięte Petclinic i JHipstera, ustalić aktywne silniki cache, TTL/eviction i integrację Hibernate. Wynik ma rozstrzygnąć, co trzeba zachować przy ewentualnej migracji.

## Metoda

- Te same pełne SHA i archiwa z manifestu badania aplikacji. Bez edytowania źródeł upstream i bez zmiany poprzednich BOM-ów/wyników.
- Kompilacja backendów z ich POM-ami, profil prod dla JHipstera; pominąć budowę zasobów przeglądarki. Zewnętrzny launcher diagnostyczny uruchamia pełny kontekst Spring i serwer HTTP na loopback z losowym portem.
- Petclinic: lokalna H2; JHipster: nowy tymczasowy Postgres, schemat upstream Liquibase. Wyłącznie lokalne dane i procesy, sprzątanie w finally.
- Odczytać manager, provider, polityki natywnego cache i ustawienia Hibernate. Wywołać prawdziwe repozytoria: zimny odczyt, ciepły odczyt, usunięcie wpisu. Zmierzyć rzeczywiste SQL, osobno przetestować cache L2 w różnych EntityManagerach.
- Osobny, jawnie zmieniony scenariusz JHipster z krótkim TTL sprawdzi wygaśnięcie bez godzinnego oczekiwania. Nie traktować go jako domyślnej konfiguracji upstream ani benchmarku obciążeniowego.
- Raport, pomiary, odtwarzalne narzędzie, PR do shape/shelfmark. Bez akceptowania migracji lub oszczędności na podstawie samego uruchomienia.

## Progress

- [x] Uruchomienie oryginalnych aplikacji.
- [x] Pomiar aktywnego cache i konfiguracji.
- [x] Cache aplikacyjny oraz Hibernate L2.
- [x] Oddzielny scenariusz TTL i ocena gotowości do migracji.
- [x] Raport, lokalna weryfikacja i materiały PR; bieżący status CI w PR.
