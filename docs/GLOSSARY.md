# Słownik domeny
| Termin | Znaczenie |
|---|---|
| Change Graph | Typowany graf znaczenia zmiany, dowodów i ustaleń |
| CGL | Język authoringu opisujący semantykę; kompiluje się do IR |
| IR | Kanoniczny model grafu, serializowany jako JSON |
| ReviewDefinition | Typy, perspektywy i reguły review; wersjonowana definicja |
| ReviewInstance | Konkretna analiza snapshotu repozytorium |
| Snapshot | Repo + base/head SHA oraz opcjonalny hash dirty treści |
| Claim | Twierdzenie z provenance; może być faktem, interpretacją lub hipotezą |
| Evidence | Referencja do kodu, testu lub artefaktu z określonego snapshotu |
| Assessment | Ocena wpływu: affected/unaffected/unknown/not_analyzed |
| ReviewRequirement | Obowiązek wynikający z polityki i zidentyfikowanego zakresu |
| Review coverage | Stopień realizacji obowiązków review, z jawnym mianownikiem |
| Review gap | Brak aktualnego spełnienia konkretnego obowiązku |
| Visited | Element został wyświetlony; nie stanowi human review |
| Reviewed | Człowiek jawnie potwierdził wykonanie review |
| Verified | Wymaganie ma odpowiedni i aktualny dowód; nie oznacza ogólnej poprawności |
| Waiver | Jawny, uzasadniony wyjątek od obowiązku; raportowany osobno |
| Stale | Dowód/ustalenie wymaga ponownej weryfikacji po zmianie |
| Lens | Perspektywa: np. zachowanie lub architektura |
| Projection | Lista/drzewo/kolumny prezentujące fragment grafu |
| View Model | Semantyczny model widoku i dostępnych akcji |
| Worker | Lokalny proces utrzymujący zadania i zapis, niezależny od TUI |
| Context package | Mały, wersjonowany zestaw danych dla pojedynczego zadania modelu |
| Development harness | Instrukcje, skille, narzędzia i role budujące produkt |
| Runtime harness | Scheduler, prompty, narzędzia i walidacja wykonujące review |
| GA | Wydanie spełniające komplet warunków odbioru dla zadeklarowanego zakresu |
