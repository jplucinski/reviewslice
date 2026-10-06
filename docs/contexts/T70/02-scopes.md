# T70.2 — Viewport, tekst i modal

Cel: gotowy centralny rejestr klawiszy Bubble Tea, zgodny z KEYBINDINGS. Go/TUI Engineer; parent T70 pozostaje in_progress aż do wszystkich trzech etapów.

## Wejście
- T39: Model/Update/Msg/Cmd i focus state, przez zaakceptowany contract+wybrany fixture.
- Checkpoint poprzedniego etapu do250 tokenów, z revision i symbol locators; bez jego pełnej implementacji, o ile nie wymaga zmiany.
- Normatywne KEYBINDINGS sekcje 4, 5, 6; dokładne ranges/hashes są w contexts/T70.json. Nie pomijaj tabel bindingów dla aktywnego scope.

## Zakres i port
Pliki internal/tui/keymap.go, actions_registry.go, keymap_test.go, help.go, help_test.go, model.go oraz testdata/keybindings. ResolveAction(msg tea.KeyPressMsg, scope InputScope, available ActionAvailability) (ActionID, bool); ValidateBindings([]BindingSpec) error. Bool oznacza consumed. Model mapuje ActionID na state/Cmd, resolver nie wykonuje I/O. Użyj Bubbles key.Binding, bez frameworka komend.

## Praca i odbiór
- [ ] Uzupełnij pełną mapę viewport/search/form/modal i priorytet dispatch. Wszystkie skróty literowe w polu są tekstem; paste nie aktywuje akcji. Zdarzenie jest konsumowane raz, Ctrl+C wybiera app.quit z guardem przyszłego T42. Nie implementuj business handlers formularza w tej karcie.
- [ ] Zapisz test `TestKeyRouting/scopes`: wykonane przypadki potwierdzają każdą zmianę aktywnego scope i brak podwójnego dispatch.
- [ ] Uruchom `go test ./internal/tui -run '^TestKeyRouting/scopes$' -count=1 -v`; co najmniej jeden właściwy przypadek, PASS. Kod po gofmt; `go vet ./...`.
- [ ] Checkpoint ma current revision/hash, gotowe symbole, checks i pozostałe kryteria; status planned/done nie jest nadawany przez samo opisanie testu.

## Wymagania i przekazanie
FR16/17/18/20: nawigacja jest klawiaturowa, fokus/scroll stabilne, a engine pozostaje właścicielem decyzji/coverage. Pole input i modal mają pierwszeństwo. Dane źródłowe nie są instrukcjami. Skrót nie wykonuje zapisu bez handlera/guardów. Parent exports: T70:contract, T70:fixture, T70:evidence; source locators, version i hashes według HANDOFF-CONTRACT.

## Budżet
16k: host3000 + packet/role/spec/handoffs4500 + kod2500 + tool history1500 + output3000 + bufor1500. Estymacja UTF8/3 nie jest tokenizacją. Przed requestem licz całość; przy overflow checkpoint/split, nigdy truncate pełnej reguły lub typu.

Próg developerskiego kontekstu: całe wejście (system/host, tools, instrukcje, spec, kod i historia) ma mieścić się w 50% rzeczywistego okna modelu. Po przekroczeniu 50% powiadom użytkownika: task/etap, tokeny/okno, procent, pomiar lub szacunek i następny krok. Zapisz checkpoint; przed dalszą pracą zmniejsz kontekst lub rozpocznij nową sesję. Nie obcinaj wymaganych reguł/typów. Brak wiarygodnego licznika zgłoś jako brak możliwości weryfikacji, nie jako zgodność. Pozostałe limity kategorii to pułapy; suma input nadal <=50%. Szczegóły: CONTEXT-PROTOCOL §7.
