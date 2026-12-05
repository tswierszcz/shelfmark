# Automatyczna klasyfikacja po imporcie DT

## Cel

Synchronizacja DT ma automatycznie uruchamiać klasyfikator dla bibliotek bez znanej klasyfikacji, zamiast wymagać ręcznego opracowania całego portfolio. Użytkownik jawnie zlecił tę zmianę po demonstracji produkcyjnej. Import i klasyfikacja pozostają osobnymi stanami widocznymi w panelu.

Tryb `organization` zachowuje działanie bez wywołań zewnętrznych. Nowy jawny tryb `automatic` korzysta najpierw z efektywnej wiedzy lokalnej/publicznej, a brakujące biblioteki kieruje do istniejącej kolejki deps.dev/GitHub/OpenRouter. Wymaga klucza OpenRouter. Istniejące klasyfikacje, także świadomie puste i wycofane, nie są zastępowane. Jedno trwałe zgłoszenie na bibliotekę zapobiega powtarzaniu prób przy każdej synchronizacji; po awarii zadania odzyskuje sweep. Niepewny wynik kończy się needs_manual, błąd transportu przechodzi istniejące ograniczone ponowienia.

## Progress

- [x] Rozpoznano brak przekazania nieznanych bibliotek DT do kolejki oraz wymagany tryb lokalny.
- [x] Trwałe zgłoszenia i odzyskiwanie, ochrona istniejącej wiedzy, tryb automatic.
- [x] Postęp klasyfikacji w API i UI integracji DT; raport odświeża się podczas pracy.
- [x] Testy import → kolejka → wynik, ponownego importu, restartu i zachowania korekt.
- [x] Weryfikacja lokalna Go/web oraz testy race.
- [x] PR do shape/shelfmark: https://github.com/tswierszcz/shelfmark/pull/45
- [ ] Zielone CI oraz wdrożenie i włączenie automatic w demo.

## Weryfikacja

- Go vet i pełne go test ./...: PASS; testy katalogu z rzeczywistym Postgresem 295 s.
- Dodatkowy test pracownika DT z HTTP mockiem i rzeczywistym Postgresem: PASS. Dwa importy, jedno wywołanie klasyfikatora, potwierdzony wynik i status API.
- Test warstwy danych i kolejki: PASS. Równoległe żądania, odzyskanie po przerwaniu między zapisem a enqueue, ochrona decyzji pustych i katalogowych (także wycofanych), zachowanie błędów oraz pending/processing po reimporcie.
- Web typecheck, 128 testów / 14 plików i build: PASS. Postęp niezależny od sukcesu inventory, odświeżanie klasyfikacji bez przeładowania raportu.
- Tryb produkcyjny nadal organization do wdrożenia zgodnego obrazu; włączenie automatic na starym obrazie spowodowałoby odmowę startu. Po wdrożeniu nowego obrazu można ustawić automatic, a maintenance podejmie także istniejące braki bez ponownego importu.
- Testy race obu nowych przepływów: PASS. Końcowy przegląd dodał atomowy claim pending/osieroconego processing, żeby opóźniony duplikat enqueue nie ponawiał zakończonego, niepewnego wyniku. Dedup w pamięci sam nie wystarczał przy wyścigu startowego sweep i maintenance; test odtwarza opóźniony duplikat oraz odzyskuje osierocone processing.
