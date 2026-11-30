# Shelfmark — centralna wiedza, lokalne dane organizacji

Status: implementacja etapami — lokalny model A oraz techniczny Catalog Server B są zaimplementowane. Aktualizacja: 2026-11-30. Lokalny klient/staging/aktywacja C są zaimplementowane i zweryfikowane na dwóch syntetycznych organizacjach. Docelowy pilotaż D pozostaje otwarty.

## Decyzja architektoniczna

Shelfmark składa się z dwóch niezależnie wdrażanych aplikacji:

1. **Catalog Server** gromadzi, weryfikuje i publikuje klasyfikacje publicznych bibliotek. Obsługuje wiele instalacji klientów, ale nie przechowuje ich projektów, SBOM-ów ani wyborów strategicznych.
2. **Organization Server** to rozwinięcie obecnej aplikacji Shelfmark. Każde wdrożenie ma własną bazę Postgres, użytkowników i połączenia z DT/Artifactory. Pobiera katalog i oblicza raporty lokalnie.

Centralny katalog jest współdzieloną wiedzą, a nie centralnym systemem zarządzania organizacjami. Jego konta instalacji służą autoryzacji pobierania katalogu. Nie wymagamy teraz dodania `organization_id` do wszystkich tabel lokalnej aplikacji.

```mermaid
flowchart TB
    Sources[Maven Central i publiczne metadane] --> Pipeline[Klasyfikacja i przegląd]
    Pipeline --> Catalog[(Centralna baza katalogu)]
    Catalog --> Publisher[Publikacja wersjonowanych wydań]
    Publisher -->|Paczki przez HTTPS| A[Instancja organizacji A]
    Publisher -->|Te same paczki przez HTTPS| B[Instancja organizacji B]
    DTA[Dependency-Track A] --> A
    AA[Artifactory A — później] -.-> A
    DTB[Dependency-Track B] --> B
    A --> DBA[(Lokalna baza A)]
    B --> DBB[(Lokalna baza B)]
    IdPA[Firmowy IdP A — OIDC] -.-> A
    IdPB[Firmowy IdP B — OIDC] -.-> B
```

Nie ma ścieżki przesyłania SBOM-ów z A lub B do centrali. Połączenia do katalogu są wychodzące z organizacji. Zapis do DT nie jest częścią projektu.

## Własność danych

| Dane | Centrala | Instancja organizacji |
| --- | --- | --- |
| Taksonomia publiczna i klasyfikacje | źródło i wersjonowane wydania | lokalna kopia wybranego wydania |
| Publiczne dowody klasyfikacji | linki, opis, pochodzenie, model/metoda, wersje | kopia dowodów z wydania |
| Projekty, wersje projektów, składy SBOM | nie otrzymuje | źródło raportów po synchronizacji z DT |
| Biblioteki wewnętrzne | nie otrzymuje | lokalne wpisy, klasyfikacja ręczna |
| Ręczne korekty i kategorie organizacji | nie otrzymuje | źródło nadrzędne względem katalogu |
| Standardy i uzasadnienia architektów | nie otrzymuje | lokalne decyzje |
| Konta i role pracowników | nie otrzymuje | lokalne mapowanie tożsamości/role |
| Konto instalacji pobierającej katalog | identyfikator, aktywność, uprawnienie, hash sekretu | sekret w konfiguracji backendu |
| Logi synchronizacji katalogu | minimalne metadane pobrania | pełny stan lokalnego importu |

Pobieranie paczek nie ujawnia listy używanych bibliotek. Centrala nadal widzi konto instalacji, adres sieciowy, czas i zamówione wydanie/ekosystem; nie obiecujemy pełnej anonimowości. Logi i retencję dokumentujemy. Członkostwo biblioteki w publicznym katalogu nie jest dowodem jej użycia przez jakąkolwiek firmę.

## Tożsamość biblioteki i klasyfikacji

Obecna tabela `libraries` identyfikuje pełny purl, zwykle z wersją. Zachowujemy te rekordy jako wystąpienia pakietu potrzebne do składu projektu. Dodajemy pojęcie **pakietu bez wersji**, na którym domyślnie opiera się klasyfikacja możliwości.

- Maven: klucz pakietu = ekosystem + groupId + artifactId, np. `maven:com.fasterxml.jackson.core:jackson-databind`.
- Kanoniczny purl, wersja, kwalifikatory i subpath pozostają zapisane w rekordzie wystąpienia. Klucz klasyfikacji domyślnie je pomija; semantycznie istotne warianty wymagają jawnego wyjątku, zamiast tworzenia przypadkowej tożsamości z surowego stringa.
- Nie utożsamiamy całego repozytorium GitHub z pakietem: różne moduły tego samego projektu mogą pełnić różne role.
- W pierwszym wydaniu reguła kategorii obowiązuje pakiet niezależnie od wersji. Wyjątki wersyjne są późniejszym rozszerzeniem protokołu. UI jasno pokazuje ten zakres i pozwala lokalnie nadpisać konkretną wersję.
- `taxonomy_key` jest stabilnym identyfikatorem kategorii, niezależnym od nazwy i lokalnego UUID. Przykład: `public:http-client`; zmiana etykiety nie zmienia klucza.
- Kategorie własne mają lokalną przestrzeń nazw, np. `local:<uuid>`, i nigdy nie są automatycznie publikowane.

Wartość klasyfikacji to **kompletny zestaw kategorii**, a nie pojedyncza operacja dodania. Każda rewizja zawiera pakiet, kategorie, zakres, pochodzenie, dowody, czas i status przeglądu. Wyniku LLM nie opisujemy liczbową pewnością, jeśli nie mamy skalibrowanej miary; rozróżniamy automated, reviewed i unclassified.

Stan unclassified oznacza brak wystarczającej wiedzy. Pusty zestaw zatwierdzony przez człowieka oznacza świadomą decyzję i nie jest tym samym stanem. Rewizje published/withdrawn i operacje wycofania są jawne; wycofana klasyfikacja nie powoduje automatycznego odtworzenia starszej.

## Nadpisania i wynik efektywny

Kolejność rozstrzygania jest deterministyczna:

1. lokalna korekta konkretnego wystąpienia pakietu, jeśli istnieje;
2. lokalna korekta pakietu bez wersji;
3. publiczna klasyfikacja z aktywnego lokalnie wydania;
4. brak klasyfikacji → do przeglądu ręcznego.

Każda korekta zastępuje cały zestaw kategorii w swoim zakresie. Pusty lokalny zestaw blokuje kategorie publiczne; usunięcie korekty przywraca dziedziczenie. UI odróżnia „wyczyść kategorie” od „przywróć katalog”. Aktualizacja centralna nigdy nie usuwa korekty i nie zmienia jej autora ani uzasadnienia.

Przykład: katalog przypisuje bibliotekę do `serialization` i `json-processing`. Organizacja ustawia lokalnie tylko `json-processing`. Kolejna aktualizacja katalogu nie dopisuje z powrotem `serialization`. Przywrócenie dziedziczenia wymaga jawnej operacji lokalnej.

W pierwszym etapie dotychczasowe wybory strategiczne pozostają przypisane do obecnych rekordów i kategorii. Nie przenosimy automatycznie decyzji z wersji na cały pakiet. Zmiana zakresu standardów jest osobnym zadaniem produktowym. Aktualizacja katalogu nie tworzy i nie kasuje strategic_marks.

Usunięcie kategorii z klasyfikacji biblioteki strategicznej tworzy ostrzeżenie „wybór wymaga przeglądu”. Znacznik jest zachowany do audytu, ale nie aktywuje reguły retire w tej kategorii, dopóki architekt nie potwierdzi poprawnego powiązania. Reaktywacja starej kategorii nie przywraca automatycznie zawieszonego wyboru. Kategorie wycofane z taksonomii zachowują klucz i historię.

## Zmiany lokalnego modelu danych

Szczegóły migracji powstaną w fazie implementacyjnej; wymagane kontrakty:

| Element | Odpowiedzialność |
| --- | --- |
| `packages` + powiązanie `libraries.package_id` | kanoniczna tożsamość bez wersji, bez utraty istniejących purl i składu projektów |
| `categories.taxonomy_key` | stabilny klucz; UUID nadal służą lokalnym relacjom |
| `catalog_releases` | wydanie, schema_version, wydanie bazowe, digest, stan staged/active/rejected, daty |
| Publiczne rewizje klasyfikacji | dane zaimportowane według wydania, oddzielone od lokalnych wpisów |
| Lokalne rewizje/nadpisania | zakres package/library, kompletny zestaw kategorii, autor, uzasadnienie, czas, aktywność |
| Historia aktywacji | poprzednie/nowe wydanie, użytkownik, wynik walidacji i podsumowanie zmian |
| Stan przeglądu standardów | wybory zawieszone po zmianie klasyfikacji, przyczyna i decyzja architekta |

Obecne `library_categories` mogą być materializowaną projekcją efektywnego zestawu dla raportów. Nie są jedynym źródłem prawdy. Projekcja ma jedno miejsce zapisu i jest aktualizowana atomowo z aktywacją/korektą. Importer oraz pipeline nie mogą omijać rozstrzygania pierwszeństwa. Jeśli aktywacja wymaga przeliczenia, stan staging jest niewidoczny dla raportów do zakończenia transakcji lub atomowego przełączenia gotowej generacji.

Wszystkie nowe zmiany schematu są kolejnymi numerowanymi parami migracji. Nie edytujemy zastosowanych migracji. Pierwsze stabilne klucze istniejących kategorii publicznych są mapowane jawną tabelą; nie mapujemy automatycznie po podobieństwie nazw.

## Centrala: pozyskiwanie, przegląd i publikacja

Pierwszy katalog powstaje z zatwierdzonej listy publicznych współrzędnych, istniejących publicznych danych oraz syntetycznych danych pilotażu. Nie kopiujemy całej bazy organizacji do centrali.

Proces: odkrycie pakietu → publiczne metadane → propozycja klasyfikacji → przegląd → niezmienna rewizja → wydanie. Dotychczasowy pipeline deps.dev/GitHub/OpenRouter jest punktem wyjścia, nie gotowym kontraktem publikacji. Ręczne zatwierdzenie i wybór zbioru wydania są rolą operatora katalogu, osobną od architekta organizacji.

Pierwsze wydanie publikuje tylko rewizje reviewed. Propozycje automated mogą być widoczne dla operatora, ale nie zmieniają raportów klientów. Gdy narzędzie będzie dojrzałe, osobny kanał automated może być świadomie włączaną opcją.

Odkrywanie na szeroką skalę w Maven Central jest kolejnym rozszerzeniem. Centralny katalog nie wymaga wcześniej sklasyfikowania całego ekosystemu. Nie ma automatycznego endpointu „wyślij brakujące biblioteki” z instalacji firmowej.

## Dystrybucja katalogu

Domyślny tryb: te same wersjonowane paczki Maven dla wszystkich instalacji. Przyrosty również obejmują cały kanał, nie są filtrowane według zależności klienta. Tryb zapytań po pojedynczych pakietach jest poza pierwszym wydaniem, ponieważ ujawniałby zainteresowanie konkretnymi bibliotekami.

Wydanie zawiera:

- rosnący numer release_seq, niezmienny release_id i wersję schematu;
- wersję taksonomii i minimalną wersję klienta;
- manifest z listą plików, ich rozmiarami i SHA-256;
- dane taksonomii oraz pełne rewizje klasyfikacji;
- jawne tombstones dla wycofań; brak wpisu w delcie nie oznacza usunięcia;
- podpis manifestu i identyfikator klucza publikującego.

Najpierw implementujemy pełny snapshot. Delty w kolejnym etapie odnoszą się do konkretnego base_release_id; luka lub niezgodna baza wymusza pełny snapshot. Numer wydania nie jest czasem ściennym ani numerem wersji biblioteki.

Proponowane API:

| Endpoint | Kontrakt |
| --- | --- |
| `GET /catalog/v1/channels/maven-reviewed/latest` | mały wskaźnik najnowszego wydania, ETag/If-None-Match i 304 |
| `GET /catalog/v1/releases/{id}/manifest` | niezmienne bajty manifestu i podpis |
| `GET /catalog/v1/releases/{id}/files/{file}` | niezmienny artefakt wskazany w manifeście |

Każdy endpoint sprawdza uprawnienie `catalog:read`; autoryzowane cache nie staje się publiczne przez przypadek. Paczki można dystrybuować ze storage, ale uprawnienia sprawdzane są przed pobraniem. Pierwsza wersja nie wymaga CDN, object storage ani osobnego brokera; interfejs magazynu ma pozwalać dodać je później.

Podpis: Ed25519 nad dokładnymi opublikowanymi bajtami manifestu; podpis oddzielnie, bez niejawnej reserializacji JSON. Zaufane klucze publiczne są dostarczane w konfiguracji/wersji klienta, nie pobierane bezwarunkowo z tego samego niezweryfikowanego wydania. Rotacja ma okres współistnienia kluczy i udokumentowany tryb awaryjny. Digest w manifeście chroni pliki, podpis potwierdza ich pochodzenie, HTTPS chroni połączenie.

Klient ogranicza rozmiar manifestu, liczbę rekordów i rozmiar po rozpakowaniu. Nie wykonuje plików ani poleceń z paczki. Listy kategorii i powiązania walidowane są przed aktywacją. Nieznany schemat, uszkodzone dane, zły podpis i próba cofnięcia latest do niższego release_seq są odrzucane z zachowaniem aktywnego wydania.

## Pobranie, podgląd i aktywacja w organizacji

1. Administrator włącza synchronizację katalogu i konfiguruje adres oraz sekret instalacji po stronie backendu.
2. Shelfmark sprawdza latest i pobiera snapshot do staging, weryfikuje podpis, digests i schemat.
3. Pokazuje różnicę: nowe klasyfikacje, zmienione zestawy kategorii, wycofania i potencjalnie dotknięte wybory strategiczne. Publicznych wpisów nie materializujemy jako faktycznie używanych bibliotek organizacji — statystyki rozdzielają rozmiar cache i inwentarz projektów.
4. Admin aktywuje wydanie po podglądzie. Architect ma dostęp do podglądu wpływu i późniejszego przeglądu standardów. Aktualizacje mogą być pobierane okresowo; pierwsza wersja nie aktywuje ich automatycznie.
5. System atomowo przełącza efektywną wiedzę i zapisuje audyt. Raporty od tej chwili pokazują nowe wydanie.

Nowa biblioteka projektu korzysta z aktywnego cache od razu. Brak wpisu daje needs_manual, nie automatyczne wywołanie centrali ani LLM. Usunięte/wycofane publiczne wpisy są unclassified, chyba że istnieje lokalna korekta.

Rollback do zachowanego, poprawnie podpisanego wydania jest osobną jawną operacją administratora z uzasadnieniem; nie jest zwykłą odpowiedzią latest. Rozstrzygnięcie lokalnych nadpisań następuje ponownie, a wcześniejsze zawieszenia standardów nie są automatycznie cofane. Przechowywane są co najmniej aktywne i poprzednie wydanie. Nie przechowujemy pełnych historycznych raportów; aktualny raport wskazuje wydanie katalogu i czas obliczenia, bez obietnicy odtworzenia całej historii.

Przy niedostępności centrali działają logowanie, DT, lokalne korekty i raporty na ostatnim wydaniu. UI pokazuje datę wydania i stan synchronizacji. Odwołanie dostępu zatrzymuje przyszłe pobrania, nie usuwa lokalnie pobranej wiedzy.

## Uwierzytelnianie ludzi i instalacji

### Dostęp instalacji do katalogu

Pierwszy pilot: indywidualny losowy token instalacji, tylko do `catalog:read`, przekazywany przez HTTPS. Centrala przechowuje hash tokenu, identyfikator instalacji, datę ważności, stan i historię rotacji. Sekret pojawia się tylko przy utworzeniu, lokalnie trafia do sekretów wdrożenia, nie do UI, logów ani repo. Rotacja dopuszcza krótki okres współistnienia dwóch tokenów. Unieważnienie i wygaśnięcie testujemy.

Docelowo, gdy organizacje wymagają integracji z IdP: OAuth 2.0 Client Credentials przez istniejący serwer autoryzacji, bez pisania własnego OAuth serwera. Token dostępu ma weryfikowane issuer, audience, termin i scope. Adapter uwierzytelniania mapuje oba warianty na wewnętrzny principal instalacji. Konto maszynowe nie uzyskuje roli administratora aplikacji.

### Logowanie pracowników do instancji firmowej

OIDC jest niezależnym etapem i korzysta z firmowego IdP. Backend obsługuje Authorization Code + PKCE, weryfikację state/nonce, issuer, audience, podpisów i czasu ważności. Przeglądarka dostaje lokalną sesję HttpOnly/Secure, a nie sekret klienta. Logout lokalny jest obowiązkowy; logout z IdP zależy od obsługi dostawcy i jest jawnie opisany.

Tożsamość zewnętrzna jest mapowana po `(issuer, subject)`, nigdy tylko po e-mailu. W pilotażu użytkowników dopuszcza admin; brak automatycznej roli admin na podstawie dowolnego claimu/domeny. Mapowanie zatwierdzonych grup na role jest konfiguracją operatora; brak dopasowania odmawia dostępu. Aktualne role admin/architect/viewer pozostają rolami lokalnymi. Konto awaryjne lokalnego administratora może pozostać, a logowanie hasłem dla pozostałych użytkowników wyłącza operator po sprawdzeniu OIDC.

Obsługa wielu klientów katalogu nie oznacza, że użytkownik A może zalogować się do aplikacji B. Ich IdP, bazy i sesje są niezależne.

## Dopasowanie do obecnego repozytorium

- Obecne `backend/cmd/shelfmark` rozwijamy jako Organization Server; dodatkowy `backend/cmd/catalog-server` uruchamia wyłącznie publiczny katalog i jego administrację.
- Wspólne typy protokołu i kluczy pakietów są małym modułem bez zależności od sesji, projektu i DT. Nie dzielimy wszystkich store i modeli między serwerami.
- Bazy i zestawy migracji są oddzielne. Obecny embed/runner migracji organizacji nigdy nie uruchamia migracji centrali; nowy serwer ma własny runner i katalog migracji.
- Centrala nie używa istniejących tras projektów/users/strategic przez przypadkowe przełączenie konfiguracji. Dwa jawne punkty startowe ograniczają zakres dostępnych funkcji.
- Pipeline klasyfikacji działa w centrali. W instancji firmowej klient OpenRouter i jego klucz przestają być wymagane; wyłączone są automatyczne połączenia do OpenRouter, GitHub i deps.dev. Tryb lokalnej klasyfikacji zewnętrznej, jeśli kiedyś dodany, wymaga oddzielnej konfiguracji i widocznej informacji.
- Nowe ustawienia trafiają do `.env.example` i dokumentacji; nie zmieniamy domyślnie produkcyjnego wdrożenia w Fly. Przełączenie istniejącej instalacji na tryb organization wymaga migracji oraz przejrzenia dotychczasowych danych.
- Nowe widoki: „Katalog wiedzy” z wersją, staging i aktywacją, „Klasyfikacja biblioteki” z dziedziczeniem i korektą. Tokeny motywu oraz istniejące komponenty pozostają podstawą UI.

## Migracja istniejących klasyfikacji

1. Wykonać backup i audyt klasyfikacji. Źródło `manual` oznacza lokalną korektę konkretnego wystąpienia; nie publikujemy jej automatycznie.
2. Istniejące `github`/`llm` zachować jako lokalne rewizje legacy w zakresie wystąpienia, z zachowaniem źródła. Nie udawać, że pochodzą z nowego katalogu ani usuwać ich przy pierwszym imporcie.
3. Nadać klucze pakietów i stabilne taxonomy_key. Nie scalać rekordów purl, jeśli zmieniłoby to relacje projektu/standardów bez uzgodnionej procedury.
4. Legacy ma pierwszeństwo jak lokalna korekta, ale UI pokazuje możliwość jawnego przejścia na dziedziczenie dla pojedynczej biblioteki lub wybranego zbioru po podglądzie różnic.
5. Publiczny seed centrali budujemy osobną zatwierdzoną listą, nie eksportem całej bazy organizacji. Przejście migracji nie inicjuje ruchu do usług zewnętrznych.

## Kierunki poza pierwszym wdrożeniem

- Delty oraz skalowanie dystrybucji po zmierzeniu rozmiaru snapshotu.
- Integracja Artifactory do lokalnego odkrywania i metadanych.
- Webhook DT po działającej synchronizacji okresowej.
- Odkrywanie bibliotek w Maven Central i kontrolowany budżet klasyfikacji.
- Dobrowolne zgłaszanie publicznych korekt do przeglądu w centrali, bez danych projektów.
- Obsługa standardów niezależnych od wersji i relacji uzupełnia/zastępuje.
- Wielu klientów w jednej instancji Organization Server dopiero jako osobny projekt z pełną izolacją danych.

## Otwarte ustalenia i mierniki pilotażu

Domyślnie projekt wybiera snapshot Maven-reviewed, ręczną aktywację, lokalne hasła na początku i token instalacji do pobierania. Do uruchomienia trzeba ustalić miejsce wdrożenia centrali i instancji organizacji, IdP jeśli wymagane, zbiór seed oraz rozmiar paczek. Nie warunkuje to napisania protokołu i pracy na syntetycznych danych.

Mierniki: udział bibliotek z użyteczną klasyfikacją, trafność potwierdzona przez architekta, liczba lokalnych korekt, koszt przygotowania rewizji, czas/rozmiar importu katalogu, liczba decyzji wymagających przeglądu po aktualizacji. Test prywatności: na logującym mocku nie pojawia się purl, nazwa projektu ani skład SBOM z organizacji.

## Podstawy protokołów

Źródła sprawdzone 2026-11-29; wybory produktu i kontrakty powyżej są projektem Shelfmark, nie wymaganiem tych standardów.

- [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html): uwierzytelnianie użytkownika nad OAuth 2.0.
- [RFC 6749, Client Credentials](https://www.rfc-editor.org/rfc/rfc6749#section-4.4): opcjonalny późniejszy dostęp maszynowy przez serwer autoryzacji.
- [RFC 9110, If-None-Match](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1.2): warunkowe pobieranie informacji o aktualnym wydaniu.
- Kontekst repo: `context/foundation/prd.md` (dotychczas single-org i brak wspólnej bazy w MVP), `backend/internal/catalog/{store,pipeline,strategic}.go`, `backend/internal/db/migrations/0002_catalog_schema.up.sql`, `context/changes/dependency-track-integration/plan.md`.

Projekt świadomie rozszerza dotychczasowy zakres MVP o współdzieloną bazę publiczną. Przed realizacją należy zapisać nowy kamień milowy w roadmapie; nie oznaczać poprzedniego MVP jako nieskończonego.
