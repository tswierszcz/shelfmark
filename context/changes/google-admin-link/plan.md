# Połączenie Google z istniejącym kontem administratora

## Cel

Administrator może połączyć własne konto z Google w Users. Ponowne podanie lokalnego hasła i OIDC potwierdzają oba konta. Email Google może być inny niż lokalny; powiązanie dotyczy UUID użytkownika i issuer/subject. Hasło pozostaje dostępne.

## Zakres

- Chronione endpointy statusu, rozpoczęcia łączenia i odłączenia. Łączenie wymaga lokalnej sesji administratora, hasła i JSON z kontrolą Origin; callback sprawdza tę samą sesję oraz aktualne konto admina.
- Jednorazowy flow z PKCE/state/nonce, bez celu łączenia w parametrach przeglądarki. Jedno aktywne połączenie na konto. Brak przenoszenia tożsamości przypisanych innym kontom.
- Odrębny audyt łączenia i odłączenia. Panel próśb nie zmienia ról kont połączonych samodzielnie. Odłączenie wymaga lokalnego hasła i unieważnia sesje Google.
- Istniejące pending dla wybranego Google może zostać połączone; publiczne logowanie i zatwierdzanie nie nadają admina.
- Bez nowych sekretów i zmiany callback URL; wdrożenie przez PR do shape/shelfmark, następnie main.

## Progress

- [x] Migracja i transakcyjne powiązanie tożsamości.
- [x] Endpointy i UI w Users.
- [x] Testy bezpieczeństwa, integracyjne i UI; backend/web gates.
- [x] Runbook.
- [x] PR do `shape/shelfmark`: [#39](https://github.com/tswierszcz/shelfmark/pull/39).

## Weryfikacja (2026-12-03)

- `go vet ./...`, `go test ./...`: wszystkie pakiety OK; po końcowym przeglądzie ponownie testy `TestGoogle*` oraz vet zmienionych pakietów.
- `npm run typecheck`, `npm test`: OK, 13 plików / 115 testów; `npm run build`: OK (prerender wymaga lokalnego serwera poza sandboxem).
- `GOOGLE_APPROVAL_BROWSER=1 go test ./internal/auth -run 'TestGoogle.*Browser' -v -count=1`: oba scenariusze Playwright OK, rzeczywisty Postgres i lokalny podpisujący OIDC, bez rzeczywistych danych Google.
- Integracja: potwierdzenie hasła i Origin/JSON, zmiana sesji, niepoprawne tokeny, wygasły flow, zmiana hasła, brak przenoszenia innego użytkownika, jedna aktywna tożsamość, równoczesna próba przejęcia subject, stare flow po odłączeniu, audyt, zachowanie lokalnego konta i ochrona migracji down.
- Browser: lokalny admin → połączenie z innym emailem Google → logowanie Google do tego samego admina bez nowego użytkownika → zarządzanie tylko z lokalnej sesji → odłączenie → stara sesja Google 401, lokalna 200. Regresja publicznego zatwierdzania viewer także OK.
- Brak wdrożenia i zmian sekretów. Rzeczywiste połączenie konta administrator wykona sam po wydaniu tej wersji.
