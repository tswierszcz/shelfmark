# Spójny układ menu między stronami

## Przyczyna

Strony używały różnych szerokości (4xl/5xl), a flex z trzema zawijanymi obszarami przestawiał linki i konto. Zmienna grubość aktywnego linku dodatkowo przesuwała kolejne zakładki. Brak rezerwacji miejsca na scrollbar mógł przesuwać kontener po załadowaniu długiej treści.

## Zmiana

Wspólny AppShell dla siedmiu zalogowanych stron: ten sam max-width i padding. Nav ma osobny rząd logo/konta i osobny rząd zawijanych zakładek. Jednolita grubość tekstu linków; aktywność zmienia kolory. Długi email jest przycinany, na telefonie pozostaje wylogowanie. Scrollbar ma zarezerwowaną przestrzeń. Uprawnienia i zestawy linków pozostają zgodne z rolą.

## Progress

- [x] Zrzuty i pomiary układu przed zmianą.
- [x] Wspólny kontener i deterministyczny układ nawigacji.
- [x] Browser: admin/architect/viewer, wszystkie dostępne strony, 320/375/768/1440 px, brak overflow i przesunięć linków.
- [x] Typecheck, 126 testów web i build SPA; [pomiary przed/po](validation.json) oraz wizualny przegląd zrzutów. 56 widoków, bez overflow; położenie menu i linków identyczne między stronami dla tej samej roli i szerokości.

Test ujawnił też przepełnienie stron Catalog/Organization przy 320 px: szeroki select kategorii i natywny file input. Ograniczono szerokość pól i grup formularzy do dostępnego kontenera; nie ukrywano overflow całej strony.
