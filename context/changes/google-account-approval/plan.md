# Google z ręczną akceptacją kont

## Cel

Użytkownik wybrał „Google + ręczna akceptacja każdego konta” jako dostęp do publicznego demo. Zaimplementować kompletny przepływ i przygotować konfigurację wdrożeniową; rzeczywiste dane OAuth i wdrożenie wymagają osobnego ustawienia w Google/Fly. Nie publikować obecnej bazy jako publicznego demo bez sprawdzenia jej zawartości.

## Zachowanie

- Opcjonalne Google OIDC (Code + PKCE), discovery i weryfikacja podpisu przez utrzymywane biblioteki. Walidacja issuer/audience/expiry, state, nonce, verified email. Jednorazowe flow w bazie, ograniczone czasowo; brak tokenów w URL frontendu, logach i sesjach.
- Pierwsze poprawne logowanie tworzy prośbę pending. Bez sesji aplikacyjnej do czasu akceptacji. Administrator widzi prośby i zatwierdza viewer/architect, odrzuca lub cofa dostęp. Domyślna rola viewer; brak publicznego nadawania ról.
- Zewnętrzna tożsamość jest przypięta do issuer/subject i UUID użytkownika, nie do samego emaila. Brak automatycznego łączenia z istniejącymi kontami. Google-only konta nie mają hasła. Istniejące logowanie hasłem pozostaje dostępne dla administratora.
- Status akceptacji sprawdzany przy każdym chronionym żądaniu sesji Google; cofnięcie dostępu działa także na już wydaną sesję. Audyt decyzji w bazie.
- Przyciski Google i prośby o dostęp, ekran pending/denied oraz panel Users. Google wyłączone, jeśli brak całej konfiguracji; niekompletna konfiguracja jest błędem startu. Niedostępność Google nie blokuje startu istniejącej aplikacji.
- Wspólne dane jednej instancji nie są tenantami użytkowników. Demo powinno zawierać wyłącznie jawne przykłady; nadanie architect umożliwia zmiany tego wspólnego portfolio.

## Weryfikacja

Rzeczywisty Postgres i lokalny podpisujący provider OIDC: pending → approval → login → role enforcement → revoke. Negatywne testy state/nonce/replay, błędnej tożsamości/podpisu/audience/expiry, niezweryfikowanego emaila, kolizji z istniejącym kontem i uprawnień przeglądu. Regresja lokalnego loginu i sesji. Testy UI oraz E2E przepływu z lokalnym providerem, standardowe backend/web gates. Żadne testy nie używają rzeczywistych kont Google.

## Progress

- [x] Schemat i przepływ przeglądu kont.
- [x] Google OIDC, jednorazowe flow i autoryzacja sesji.
- [x] UI logowania, pending i akceptacji.
- [x] Testy bezpieczeństwa/integracyjne/UI/E2E i gates.
- [x] Runbook i konfiguracja; odbiór rzeczywistego Google i produkcji jawnie osobno.
- [x] PR do `shape/shelfmark`: [#37](https://github.com/tswierszcz/shelfmark/pull/37).

## Wyniki weryfikacji (2026-12-02)

- `npm run typecheck`, `npm test`: OK, 12 plików / 109 testów.
- `npm run build`: OK (poza sandboxem, ponieważ prerender uruchamia lokalny serwer).
- `go vet ./...`: OK; `go mod tidy` porządkuje bezpośrednie zależności OIDC/OAuth2/Jose.
- `go test ./...`: OK, wszystkie pakiety backendu.
- `GOOGLE_APPROVAL_BROWSER=1 go test ./internal/auth -run TestGoogle -v -count=1`: OK, rzeczywiste kontenery Postgres i lokalny podpisujący OIDC, wszystkie testy Google bez skipów, w tym Playwright (1/1).
- Przepływ browser: pending bez sesji → lokalny admin → approval viewer → ponowne Google login → ograniczenia viewer → revoke → odrzucenie istniejącej sesji i kolejnego logowania.
- Testy backendowe obejmują niepoprawny issuer/audience/podpis/expiry/iat/nonce/email_verified, state mismatch/expiry/replay, konflikt rewizji, zakaz roli admin, kolizję emaila bez łączenia, audyt, brak hasła Google-only oraz up/down migracji z ochroną istniejących kont.
- Uzupełniono `.env.example` i `docs/runbook.md`: konfiguracja OAuth, obsługa akceptacji/cofnięcia, współdzielone dane demo, lokalne testy i osobny odbiór wdrożenia.
- Rzeczywiste Google OAuth i produkcja nie zostały skonfigurowane ani wdrożone; odbiór wymaga danych klienta, weryfikacji zawartości bazy demo oraz smoke testu z kontem Google.
