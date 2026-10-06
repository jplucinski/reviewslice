# T70.3 — Pomoc, fallback i odbiór

Cel: gotowy centralny rejestr klawiszy Bubble Tea, zgodny z KEYBINDINGS. Go/TUI Engineer; parent T70 pozostaje in_progress aż do wszystkich trzech etapów.

## Wejście
- T39: Model/Update/Msg/Cmd i focus state, przez zaakceptowany contract+wybrany fixture.
- Checkpoint poprzedniego etapu do250 tokenów, z revision i symbol locators; bez jego pełnej implementacji, o ile nie wymaga zmiany.
- Normatywne KEYBINDINGS sekcje 7, 9; dokładne ranges/hashes są w contexts/T70.json. Nie pomijaj tabel bindingów dla aktywnego scope.

## Zakres i port
Pliki internal/tui/keymap.go, actions_registry.go, keymap_test.go, help.go, help_test.go, model.go oraz testdata/keybindings. ResolveAction(msg tea.KeyPressMsg, scope InputScope, available ActionAvailability) (ActionID, bool); ValidateBindings([]BindingSpec) error. Bool oznacza consumed. Model mapuje ActionID na state/Cmd, resolver nie wykonuje I/O. Użyj Bubbles key.Binding, bez frameworka komend.

## Praca i odbiór
- [ ] Zbuduj pomoc/pasek z tego samego registry; sprawdź kompletność wszystkich ActionID i fallback bez Alt. T70 sprawdza routing/etykiety; real terminal matrix należy do T43. Uruchom pełny TestKeyRouting i TestHelp.
- [ ] Zapisz test `TestHelp`: wykonane przypadki potwierdzają każdą zmianę aktywnego scope i brak podwójnego dispatch.
- [ ] Uruchom `go test ./internal/tui -run '^TestHelp$' -count=1 -v`; co najmniej jeden właściwy przypadek, PASS. Kod po gofmt; `go vet ./...`.
- [ ] Checkpoint ma current revision/hash, gotowe symbole, checks i pozostałe kryteria; status planned/done nie jest nadawany przez samo opisanie testu.

## Wymagania i przekazanie
FR16/17/18/20: nawigacja jest klawiaturowa, fokus/scroll stabilne, a engine pozostaje właścicielem decyzji/coverage. Pole input i modal mają pierwszeństwo. Dane źródłowe nie są instrukcjami. Skrót nie wykonuje zapisu bez handlera/guardów. Parent exports: T70:contract, T70:fixture, T70:evidence; source locators, version i hashes według HANDOFF-CONTRACT.

## Budżet
16k: host3000 + packet/role/spec/handoffs4500 + kod2500 + tool history1500 + output3000 + bufor1500. Estymacja UTF8/3 nie jest tokenizacją. Przed requestem licz całość; przy overflow checkpoint/split, nigdy truncate pełnej reguły lub typu.

Końcowy gate: `go test ./internal/tui -run "^(TestKeyRouting|TestHelp)$" -count=1 -v` oraz wszystkie requiredChecks manifestu T70. Poprzednie scopes nadal przechodzą; dopiero wtedy parent może trafić do review.

Próg developerskiego kontekstu: całe wejście (system/host, tools, instrukcje, spec, kod i historia) ma mieścić się w 50% rzeczywistego okna modelu. Po przekroczeniu 50% powiadom użytkownika: task/etap, tokeny/okno, procent, pomiar lub szacunek i następny krok. Zapisz checkpoint; przed dalszą pracą zmniejsz kontekst lub rozpocznij nową sesję. Nie obcinaj wymaganych reguł/typów. Brak wiarygodnego licznika zgłoś jako brak możliwości weryfikacji, nie jako zgodność. Pozostałe limity kategorii to pułapy; suma input nadal <=50%. Szczegóły: CONTEXT-PROTOCOL §7.
