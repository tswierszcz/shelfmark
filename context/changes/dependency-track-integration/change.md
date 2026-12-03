---
change_id: dependency-track-integration
title: Synchronizacja projektów Dependency-Track do Shelfmark
status: implementing
created: 2026-11-29
updated: 2026-11-30
archived_at: null
---

## Notes

Organizacja użytkownika korzysta z Dependency-Track i Artifactory. Pierwsza integracja pobiera wybrane projekty i ich inwentarze z Dependency-Track. Klasyfikacje, standardy i raporty są przechowywane w Shelfmark dla tej organizacji. Nie zapisuje wyników do Dependency-Track.

Plan zakłada jedną organizację i jedną instancję DT na wdrożenie Shelfmark, działające z dostępem do sieci organizacji. Nie zakłada dostępu publicznego shelfmark.online do wewnętrznych systemów. Artifactory, indeksowanie Maven Central, webhooki i agent wysyłający dane do usługi zewnętrznej pozostają kolejnymi, niezależnymi rozszerzeniami.

Zaimplementowano wycinek ręcznej synchronizacji (fazy 1–3) i zweryfikowano go na syntetycznym kontrakcie. Faza 4 dodaje opcjonalny harmonogram w Postgresie, ograniczone odzyskiwanie, retencję i logi eksploatacyjne. Kontrakt DT 5.2.2 potwierdzono na rzeczywistym lokalnym serwerze z pięcioma samodzielnie wygenerowanymi BOM-ami. Pełny pilotaż techniczny pracownika/API na tej instancji przeszedł 13 scenariuszy, w tym awarię, restarty i rzeczywisty harmonogram. Środowisko organizacji i pilotaż produkcyjny pozostają osobnymi krokami.

**Rozwinięcie architektury 2026-11-29:** [centralny katalog i instancje organizacji](../federated-classification-catalog/design.md). Przed wdrożeniem konektora wprowadzić lokalne warstwy klasyfikacji (etap A tamtego planu). Docelowo klasyfikacje publiczne są pobierane z katalogu, a brakujące/wewnętrzne biblioteki pozostają do lokalnego przeglądu, bez automatycznych wywołań usług LLM z instancji firmowej.
