# Decyzje architekta przy wskazaniach redundancji

## Cel i zakres

Architekt zapisuje decyzję i uzasadnienie przy wskazaniu projektu: do zbadania, obie biblioteki potrzebne, kandydat do migracji, migracja odrzucona. Viewer czyta decyzje i historię. Decyzja kandydata nie oznacza zatwierdzonej ani wykonanej migracji i nie zmienia klasyfikacji, standardu czy flag raportu.

Jedno wskazanie dotyczy projektu, kategorii i ekosystemu: co najmniej dwa różne pakiety bezpośrednie z potwierdzonym grafem albo istniejąca flaga kandydata względem standardu. Różne wersje jednego pakietu nie tworzą redundancji funkcjonalnej. Wskazania pokazują wersje, zakresy, źródło klasyfikacji i aktualny standard.

Historia jest dopisywana. Zapis wymaga uzasadnienia, wersji ostatniej decyzji i skrótu aktualnego kontekstu. Zmiana członkostwa/wersji, scope, roli, klasyfikacji lub standardu oznacza zapis jako nieaktualny; równoległy zapis i stary kontekst dają 409. Brak wskazania w nowym raporcie pozostawia wcześniejszą decyzję dostępną jako archiwalną. Ponowny import identycznych danych zachowuje aktualność. Decyzje nie przechodzą między projektami ani kategoriami.

Migracja 0016 dodaje tabelę historii z FK do projektu (usunięcie projektu usuwa jego historię). Autor zapisany jako identyfikator UUID i email w momencie decyzji, bez FK do konta: usunięcie użytkownika zachowuje historię. Down usuwa historię decyzji. Bez nowych ustawień i wywołań zewnętrznych.

## Progress

- [x] Plan i zakres po przeglądzie istniejących raportów.
- [x] Model wskazań, trwała historia i walidacja współbieżności.
- [x] API z uprawnieniami i ochroną żądań zapisu.
- [x] UI raportu: decyzja, uzasadnienie, aktualność i historia.
- [x] Testy Postgres, role, UI i rzeczywisty przepływ przeglądarkowy.
- [x] Lokalne bramki backend/web oraz materiały PR; bieżący wynik CI sprawdzany w PR.

## Odbiór

Dwa projekty z tą samą kategorią nie współdzielą decyzji. Odczyt i zapis istnieją na rzeczywistym Postgresie; pusta lista to []. Inny architekt nie nadpisuje niezauważenie nowszego zapisu. Zmiana inwentarza/klasyfikacji/standardu unieważnia stary kontekst; usunięcie wskazania zachowuje historię, a usunięcie autora nie usuwa uzasadnienia. Viewer nie zapisuje. UI pokazuje błąd/konflikt i nie przenosi danych przy szybkiej zmianie projektu. Browser: zapis → przeładowanie → historia → zmiana kontekstu → ponowny przegląd.

Kolejny etap pilotażu organizacji pozostaje zależny od dostępu do jej bazy/projektów; ta implementacja nie deklaruje wykonania migracji na kopii produkcji ani zatwierdzenia publicznego seeda.

## Weryfikacja (2026-12-05)

`go vet ./...` i `go test ./...` — PASS; katalog 276,6 s, rzeczywiste tymczasowe bazy Postgres. Test nowego modelu obejmuje zapis, idempotencję importu, dwie równoczesne decyzje, stare wersje/konteksty, scope, klasyfikację, standard, zmianę wersji, archiwizację, usunięcie autora/projektu i migrację down/up. HTTP: aktualna sesja UUID, role, Origin/schemat, JSON, trailing body i konflikt.

Web: typecheck, 14 plików / 126 testów i build SPA — PASS. Siedem testów nowego komponentu obejmuje trwały zapis, viewer, nieaktualność/archiwum, konflikt z zachowaniem draftu, błędy/pustą listę, odświeżenie importu tego samego projektu i spóźnioną odpowiedź innego projektu.

Browser: produkcyjny mux, rzeczywisty Postgres i build SPA, bez stubów API. Przypięte BOM-y Petclinic/JHipster/Checkstyle, weryfikacja hashy i 260 członkostw; istniejące przypisania badawcze zastosowane lokalnie. Sprawdzono zapis → reload → historia → zmiana scope → ponowny przegląd → brak wskazania z zachowaniem historii → viewer/403 zapisu. Zapisano dwa testowe przeglądy. Nie zatwierdzono żadnej migracji organizacji.

Na dodatkową prośbę użytkownika poprawiono [układ menu](../navigation-layout/plan.md). Łącznie 4 testy Playwright PASS, w tym 56 widoków menu dla trzech ról i czterech szerokości. Zrzuty sprawdzono wizualnie. Artefakty lokalne: `/tmp/shelfmark-finding-review-browser/`; kontener fixture sprzątnięty.

[Pilotaż organizacji — przygotowanie](pilot-readiness.md) określa potrzebne dane i kryteria odbioru. Nie wykonano migracji na kopii rzeczywistej bazy, publikacji/aktywacji seeda ani odbioru właścicieli aplikacji.
