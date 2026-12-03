---
change_id: federated-classification-catalog
title: Centralny katalog klasyfikacji i lokalne instancje organizacji
status: implementing
created: 2026-11-29
updated: 2026-11-30
archived_at: null
---

## Notes

Projekt rozwija uzgodniony model: centralna baza wiedzy o publicznych bibliotekach, osobne instalacje Shelfmark w organizacjach, lokalne raporty i decyzje. Nie jest to wspólna baza projektów wielu firm. Integracja Dependency-Track jest konsumentem lokalnego modelu wiedzy.

- `design.md`: architektura, odpowiedzialność za dane, protokół dystrybucji, tożsamość bibliotek, nadpisania i uwierzytelnianie.
- `plan.md`: etapy implementacji, zależności względem DT i kryteria odbioru.

Założenia do pilotażu: Maven, jedna organizacja na lokalną instancję, jedna centrala katalogu, pobieranie wersjonowanych paczek bez przesyłania listy zależności organizacji. OIDC jest przewidziane jako niezależny etap. Model lokalny A działa, a techniczny wycinek B dodaje osobny Catalog Server, podpisane niezmienne snapshoty, przegląd propozycji i tokeny instalacji. Nie wykonano wdrożenia ani połączenia z systemami organizacji. Etap C dodaje lokalny klient, staging, podgląd, aktywację/rollback i UI. Pełny test używa rzeczywistego katalogu i dwóch odseparowanych organizacji; wspólny pilotaż docelowego portfolio pozostaje etapem D.
