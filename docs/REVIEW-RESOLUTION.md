# Korekty po review: plan wykonawczy Go

Status: poprawki dokumentacji wprowadzone; implementacja i testy produktu pozostają planned. Historyczny raport review jest odrębnym artefaktem; ten plik opisuje aktualne przypisanie pracy.

| Uwaga | Poprawka | Dowód odbioru podczas implementacji |
|---|---|---|
| R1: detektory i safety poza pipeline | T13 przed T14; T63 scala T15–T18/T59; T19 i T22 konsumują wynik. CLI T38 wymaga feedback T35. | Q63/Q22: Spring/API/data/test refs w rzeczywistym pipeline; path guards przed odczytem. |
| R2: brak wcześniejszego engine/store contract | T61 tworzy source contract; T62 engine aggregate/store przed T28/T29. | Q62/Q28: adapter kompiluje się bez późniejszego service; atomic dedup/result/version. |
| R3: brak transportu workera | T64 lifecycle/discovery/ACL; T65 local API/server/client/composition root przed klientami. | Q64/Q65: dwa procesy, concurrent start, auth, mismatch, lost response/replay. |
| R4: niekompletny limit kosztu | T66 trwałe rezerwacje; T67 ModelGate z safety/pricing/reserve/settle; T26 używa go przy każdej próbie. | Q66/Q67/Q26: limit100/dwie próby70, timeout+restart, unknown price, retry/repair. |
| R5: niezgodny scope plików | T68 dostarcza faktyczne pliki harnessu; T20 ma analysis/model.go; T69 tworzy presentation primitives przed T40/T41. Dopisano wiring i odpowiednie testy. | Q68/Q20/Q69/Q40/Q41; każda definicja ma właściciela i allowed path. |

70 kart, 484–756 h przed rezerwą; z20% rezerwą 581–907 h. Przyrost58–92 h pokrywa dziewięć wydzielonych rezultatów T61–T69; dodatkowe4–6 h obejmuje rejestr key bindings T70. To szacunek planu, nie wynik pomiaru czasu implementacji.

Kontrola dokumentów obejmuje: linki, 26 FR, Q01–Q70, zgodność sum, DAG, osiągalność wszystkich kart z T58 oraz jawne zależności integracji source/storage/worker/budget/UI. Samo to nie dowodzi kompilacji przyszłego kodu; taki dowód jest kryterium właściwej karty.
