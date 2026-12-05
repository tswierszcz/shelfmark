# Odbiór rzeczywistego pilota — przygotowanie

Narzędzie decyzji umożliwia zapis oceny wskazań. Odbiór techniczny na publicznych aplikacjach nie zamyka odbioru organizacji.

## Dane i ustalenia potrzebne do startu

- Wskazana organizacja i właściciel pilota; 3–5 uzgodnionych projektów oraz właściciele aplikacji oceniający raporty.
- Rzeczywiste SBOM-y albo dostęp instalacji do uzgodnionego Dependency-Track, zgodnie z istniejącym runbookiem. Sekrety dostarcza operator poza repo i czatem.
- Izolowana kopia istniejącej bazy z kontrolą dostępu, odtworzona z backupu przez operatora. Nie używać produkcyjnego DATABASE_URL do testów.
- Zatwierdzony zakres publicznej wiedzy i standardów. Dotychczasowy publiczny seed jest zbiorem propozycji do przeglądu, nie automatycznie zatwierdzonym standardem.

## Kolejność odbioru

1. Na kopii bazy zapisać bazowe liczby użytkowników, projektów, członkostw, efektywnych klasyfikacji i standardów oraz przykładowe raporty. Zastosować brakujące migracje przez zwykły start testowego serwera. Porównać dane i raporty, sprawdzić lokalne korekty oraz logowanie. Migracja 0016 dodaje pustą historię decyzji.
2. Przejrzeć propozycje katalogu według źródeł i zgodnie z `docs/catalog-server.md`. Dopiero po jawnym przeglądzie opublikować podpisane wydanie; w instancji pilota wykonać staging, preview i osobno aktywację. Zweryfikować zachowanie lokalnych korekt. Nie traktować klasyfikacji jako dowodu zamienności.
3. Wykonać ręczny import/synchronizację wybranych projektów i sprawdzić role bezpośrednie, zakresy, pominięcia i nieznane klasyfikacje. Harmonogram pozostawić wyłączony do oceny ręcznego przebiegu.
4. Z właścicielami aplikacji ocenić pierwsze 10 wskazań lub wszystkie dostępne, jeśli jest ich mniej. Zapisać status i konkretny powód. Zestawić liczbę wskazań przydatnych do dalszego badania, bibliotek potrzebnych równocześnie, odrzuconych migracji oraz brakujących danych. Kandydat nie jest zatwierdzoną migracją.
5. Powtórzyć import bez zmian — decyzje pozostają aktualne. Kontrolowana zmiana wersji/scope/standardu powinna wymagać ponownego przeglądu. Sprawdzić dostęp viewera i brak zapisu, zachowanie historii oraz raport po awarii źródła.
6. Ocenić przydatność wyników i koszt ręcznego przeglądu. Dopiero wtedy zdecydować o dalszym pilotażu i włączeniu harmonogramu. Każda migracja biblioteki ma osobny kontrakt i ocenę kosztu.

## Stan

Przygotowano procedurę. Brak danych/dostępu konkretnej organizacji w tym zadaniu; nie wykonano migracji na kopii jej bazy, publikacji seeda, aktywacji produkcyjnego katalogu ani odbioru przez właścicieli aplikacji. Procedury operacyjne i uprawnienia: `docs/runbook.md`; katalog: `docs/catalog-server.md`.
