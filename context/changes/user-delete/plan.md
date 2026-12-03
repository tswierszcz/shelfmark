# Usuwanie użytkowników

## Cel

Administrator usuwa inne konta w Users po potwierdzeniu konkretnego użytkownika. Konto traci dostęp hasłem i Google; wspólne portfolio pozostaje bez zmian. Brak usuwania własnego konta i ostatniego administratora.

## Zakres

- DELETE po UUID, kontrola roli i Origin/JSON, potwierdzenie emaila celu. Transakcja ponownie sprawdza aktualnego administratora i serializuje usuwanie.
- Usunięcie powiązań Google i flow. Historia powiązań/przeglądu zachowana w audycie usunięcia, bez haseł i tokenów. Nowe Google wymaga ponownego zatwierdzenia lub jawnego połączenia.
- Sesje hasłowe związane z UUID użytkownika i sprawdzane w bazie przy żądaniach. Stara sesja nie działa po ponownym utworzeniu konta z tym samym emailem. Wdrożenie wymaga jednorazowego ponownego logowania starszych sesji hasłowych; istniejące sesje Google pozostają zgodne.
- UI: Delete user, jawne potwierdzenie, anulowanie, błędy i odświeżenie list użytkowników/próśb Google. Własne konto oznaczone You.
- Migracja 0015 tylko dodaje audyt; nie zmienia zastosowanych migracji.

## Progress

- [x] Backend, sesje i migracja.
- [x] UI i testy.
- [x] Gates i browser.
- [x] Runbook.
- [x] PR do `shape/shelfmark`: [#41](https://github.com/tswierszcz/shelfmark/pull/41).

## Weryfikacja (2026-12-03)

- `go vet ./...`, `go test ./...`: wszystkie pakiety backendu OK.

- `npm run typecheck`, `npm test`: OK, 13 plików / 119 testów. Build SPA: OK.
- `TestDeleteUser*`: rzeczywisty Postgres, lokalne i Google-only/połączone konta, niepoprawne potwierdzenie/Origin/Content-Type/uprawnienia, zakaz self-delete także z Google, brak reaktywacji starych sesji po ponownym utworzeniu konta, stale UUID, odrzucenie cookies bez UUID, transakcyjny rollback przy błędzie końcowego DELETE, zachowanie projektu i audytu oraz równoczesne usuwanie administratorów.
- `GOOGLE_APPROVAL_BROWSER=1 go test ./internal/auth -run 'Test(Google.*Browser|UserDeleteBrowser)' -v -count=1`: trzy scenariusze Playwright OK, rzeczywisty Postgres i lokalny podpisujący OIDC. Potwierdzenie/anulowanie, usunięcie lokalnego i Google użytkownika, 401 aktywnych sesji, odświeżenie list i przeładowanie strony; regresja logowania/łączenia Google.
- Bez wdrożenia i zmian sekretów. Użytkownicy ze starszą sesją hasłową będą musieli zalogować się ponownie po wydaniu tej wersji.
