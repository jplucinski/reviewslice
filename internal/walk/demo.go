package walk

import (
	"fmt"
	"strings"
	"time"

	"github.com/jedrz/changegraph/internal/review"
)

// DemoReview is a fixed graph and the file text the deck renders.
// Ids, titles, and source lines are the same on every call.
func DemoReview() (review.Graph, map[string]Blob) {
	snap := review.SnapshotRef{RepoID: "demo", BaseSHA: "base0001", HeadSHA: "head0001"}
	fact := demoProvenance(snap, review.AuthorTool, review.StatusFact)
	human := demoProvenance(snap, review.AuthorHuman, review.StatusFact)
	riskProv := demoProvenance(snap, review.AuthorAgent, review.StatusHypothesis)
	questionProv := demoProvenance(snap, review.AuthorAgent, review.StatusUnknown)

	files := demoFiles()
	risks := demoRisks()
	questions := demoQuestions()
	topics := demoTopics()

	nodes := []review.Node{
		{
			ID: "ch", Type: review.NodeTypeChange, Title: "Demo",
			Summary: "Checkout zapisuje kwotę, walutę i linie zamówienia. " +
				"Płatność idzie przez bramkę, stan magazynu przez klienta, a paragon mailem. " +
				"Część kwot jest w groszach, część w złotych. " +
				"Nowe klasy nie mają jeszcze testów regresji.",
			Provenance: fact,
		},
		{
			ID: "intent", Type: review.NodeTypeIntent, Title: "Kwota zamówienia",
			Summary:    "Zapisać kwotę, walutę i pozycje, i przeprowadzić płatność.",
			Provenance: human,
		},
	}
	var edges []review.Edge
	edges = append(edges, review.Edge{
		ID: "e-intent-ch", FromID: "intent", Relation: "specifies", ToID: "ch", Provenance: human,
	})
	for _, risk := range risks {
		nodes = append(nodes, review.Node{
			ID: review.NodeID(risk.id), Type: review.NodeTypeRisk, Title: risk.title,
			Summary: risk.summary, Provenance: riskProv,
		})
		edges = append(edges, review.Edge{
			ID: review.EdgeID("e-" + risk.id), FromID: review.NodeID(risk.id), Relation: "about",
			ToID: review.NodeID(risk.about), Provenance: riskProv,
		})
	}
	for _, question := range questions {
		nodes = append(nodes, review.Node{
			ID: review.NodeID(question.id), Type: review.NodeTypeQuestion, Title: question.title,
			Summary: question.summary, Provenance: questionProv,
		})
		edges = append(edges, review.Edge{
			ID: review.EdgeID("e-" + question.id), FromID: review.NodeID(question.id), Relation: "about",
			ToID: review.NodeID(question.about), Provenance: questionProv,
		})
	}
	for _, topic := range topics {
		nodes = append(nodes, review.Node{
			ID: review.NodeID(topic.id), Type: topic.kind, Title: topic.title,
			Summary: topic.summary, Provenance: fact,
		})
		edges = append(edges, review.Edge{
			ID: review.EdgeID("e-" + topic.id), FromID: review.NodeID(topic.id), Relation: "about",
			ToID: review.NodeID(topic.about), Provenance: fact,
		})
	}

	blobs := make(map[string]Blob, len(files))
	for _, file := range files {
		node := review.Node{
			ID: review.NodeID(file.id), Type: review.NodeTypeBehavior, Title: file.path,
			Summary: file.summary, Provenance: fact,
		}
		if file.before != "" {
			ref := demoRef(snap, review.SideBase, file.path, file.before)
			node.Before = &ref
		}
		if file.after != "" {
			ref := demoRef(snap, review.SideHead, file.path, file.after)
			node.After = &ref
		}
		nodes = append(nodes, node)
		blobs[file.id] = Blob{Before: file.before, After: file.after}
		edges = append(edges, review.Edge{
			ID: review.EdgeID("e-ch-" + file.id), FromID: "ch", Relation: "affects",
			ToID: review.NodeID(file.id), Provenance: fact,
		})
	}

	g := review.Graph{
		SchemaVersion: "1.0",
		GraphID:       "g-demo",
		Snapshot:      snap,
		Completeness:  "partial",
		Nodes:         nodes,
		Edges:         edges,
		Assessments: []review.Assessment{
			{Dimension: review.DimBehavior, Status: review.ImpactAffected, Rationale: "checkout, płatność i paragon"},
			{Dimension: review.DimArchitecture, Status: review.ImpactAffected, Rationale: "nowe typy Money, Receipt i bramka"},
			{Dimension: review.DimData, Status: review.ImpactAffected, Rationale: "Order.total, waluta i linie"},
			{Dimension: review.DimContracts, Status: review.ImpactUnknown, Rationale: "brak kontraktu bramki"},
			{Dimension: review.DimIntegrations, Status: review.ImpactAffected, Rationale: "magazyn i poczta"},
			{Dimension: review.DimRuntime, Status: review.ImpactNotAnalyzed, Rationale: "nie sprawdzano"},
		},
	}
	return g, blobs
}

type demoNote struct {
	id, title, summary, about string
}

func demoRisks() []demoNote {
	return []demoNote{
		{"risk-01", "Null z load", "OrderService.load zwraca Order bez ustawionego id. Wywołanie dalej czyta id przy płatności.", "f02"},
		{"risk-02", "Jednostki kwoty", "Money trzyma grosze, a Order.total bywa już w złotych. Mnożenie przez 100 pojawia się w dwóch miejscach.", "f04"},
		{"risk-03", "Podwójne obciążenie", "CheckoutController woła gateway.charge także po błędzie zapisu. Brak idempotency key.", "f05"},
		{"risk-04", "Stan magazynu", "InventoryClient.reserve nie cofa rezerwacji, gdy płatność padnie. Stan zostaje zajęty.", "f07"},
		{"risk-05", "Rabat po podatku", "DiscountPolicy liczy procent od kwoty brutto. TaxCalculator liczy podatek wcześniej.", "f12"},
		{"risk-06", "Pusty paragon", "ReceiptMailer wysyła treść nawet gdy linie są puste. Adres bierze z zamówienia bez sprawdzenia.", "f10"},
		{"risk-07", "Wyścig zapisu", "OrderRepository.save nie ma wersji wiersza. Dwa checkouty nadpisują ten sam Order.", "f08"},
		{"risk-08", "Timeout bramki", "PaymentGateway czeka bez limitu. Zawieszona bramka trzyma wątek kontrolera.", "f06"},
	}
}

type demoTopic struct {
	id, title, summary, about string
	kind                      review.NodeType
}

func demoTopics() []demoTopic {
	return []demoTopic{
		{"arch-01", "Kontroler i porty", "CheckoutController trzyma serwis, bramkę, magazyn i pocztę.", "f05", review.NodeTypeArchitecture},
		{"arch-02", "Money jako typ", "Kwota wychodzi z Order do osobnego typu Money.", "f04", review.NodeTypeArchitecture},
		{"data-01", "Order.total", "Kwota, waluta i linie siedzą na Order.", "f01", review.NodeTypeData},
		{"data-02", "Grosze", "Money trzyma kwotę w groszach.", "f04", review.NodeTypeData},
		{"contract-01", "charge bez kontraktu", "PaymentGateway.charge nie ma ustalonego kontraktu ani klucza.", "f06", review.NodeTypeContract},
		{"integ-01", "Magazyn", "InventoryClient rezerwuje stan poza zapisem zamówienia.", "f07", review.NodeTypeIntegration},
		{"integ-02", "Poczta", "ReceiptMailer wysyła paragon poza transakcją zapisu.", "f10", review.NodeTypeIntegration},
		{"runtime-01", "Wątek kontrolera", "Timeout bramki trzyma wątek CheckoutController.", "f06", review.NodeTypeRuntime},
		{"impl-01", "checkout", "Podatek, rabat, płatność i paragon składają się w CheckoutController.checkout.", "f05", review.NodeTypeImplementation},
		{"ev-01", "Brak testu Order", "Nowe total i currency nie mają testu.", "f01", review.NodeTypeEvidence},
	}
}

func demoQuestions() []demoNote {
	return []demoNote{
		{"question-01", "Jednostka total", "Czy Order.total jest w groszach, czy w złotych?", "f01"},
		{"question-02", "Waluta domyślna", "Co się dzieje, gdy Order.currency jest puste? PLN czy błąd?", "f01"},
		{"question-03", "Idempotencja", "Czy charge ma przyjmować klucz, czy checkout ma go trzymać sam?", "f06"},
		{"question-04", "Cofanie rezerwacji", "Kto woła release: kontroler, czy klient magazynu po wyjątku?", "f07"},
		{"question-05", "Zaokrąglenie rabatu", "Rabat w groszach obcina ułamek, czy zaokrągla w górę?", "f12"},
		{"question-06", "Adres paragonu", "Czy pusty email ma pominąć wysyłkę, czy zostać w kolejce?", "f10"},
	}
}

type demoSource struct {
	id, path, summary, before, after string
}

func demoFiles() []demoSource {
	return []demoSource{
		{"f01", "Order.java", "kwota, waluta i linie", demoOrderBefore(), demoOrderAfter()},
		{"f02", "OrderService.java", "load bez id", "", demoService()},
		{"f03", "OrderLine.java", "pozycja zamówienia", "", demoOrderLine()},
		{"f04", "Money.java", "grosze i waluta", demoMoneyBefore(), demoMoneyAfter()},
		{"f05", "CheckoutController.java", "ścieżka checkout", demoController(false), demoController(true)},
		{"f06", "PaymentGateway.java", "obciążenie karty", "", demoGateway()},
		{"f07", "InventoryClient.java", "rezerwacja stanu", demoInventory(false), demoInventory(true)},
		{"f08", "OrderRepository.java", "zapis bez wersji", demoRepository(false), demoRepository(true)},
		{"f09", "Receipt.java", "treść paragonu", "", demoReceipt()},
		{"f10", "ReceiptMailer.java", "wysyłka paragonu", "", demoMailer()},
		{"f11", "TaxCalculator.java", "podatek przed rabatem", demoTax(false), demoTax(true)},
		{"f12", "DiscountPolicy.java", "procent od brutto", "", demoDiscount()},
	}
}

func demoOrderBefore() string {
	return demoClass("Order", ""+
		"    String id;\n"+
		"    String customerId;\n")
}

func demoOrderAfter() string {
	return demoClass("Order", ""+
		"    String id;\n"+
		"    String customerId;\n"+
		"    int total;\n"+
		"    String currency;\n"+
		"    List<OrderLine> lines;\n"+
		"\n"+
		"    int totalMinor() {\n"+
		"        int sum = 0;\n"+
		"        for (OrderLine line : lines) {\n"+
		"            sum += line.qty * line.unitMinor;\n"+
		"        }\n"+
		"        return sum;\n"+
		"    }\n")
}

func demoService() string {
	return demoClass("OrderService", ""+
		"    private final OrderRepository orders;\n"+
		"\n"+
		"    OrderService(OrderRepository orders) {\n"+
		"        this.orders = orders;\n"+
		"    }\n"+
		"\n"+
		"    Order load(String id) {\n"+
		"        Order found = orders.find(id);\n"+
		"        if (found == null) {\n"+
		"            return new Order();\n"+
		"        }\n"+
		"        return found;\n"+
		"    }\n"+
		"\n"+
		"    void save(Order order) {\n"+
		"        orders.save(order);\n"+
		"    }\n")
}

func demoOrderLine() string {
	return demoClass("OrderLine", ""+
		"    String sku;\n"+
		"    int qty;\n"+
		"    int unitMinor;\n"+
		"\n"+
		"    int lineTotal() {\n"+
		"        return qty * unitMinor;\n"+
		"    }\n")
}

func demoMoneyBefore() string {
	return demoClass("Money", ""+
		"    int amount;\n"+
		"\n"+
		"    Money plus(Money other) {\n"+
		"        Money sum = new Money();\n"+
		"        sum.amount = amount + other.amount;\n"+
		"        return sum;\n"+
		"    }\n")
}

func demoMoneyAfter() string {
	return demoClass("Money", ""+
		"    int minor;\n"+
		"    String currency;\n"+
		"\n"+
		"    static Money ofMinor(int minor, String currency) {\n"+
		"        Money money = new Money();\n"+
		"        money.minor = minor;\n"+
		"        money.currency = currency;\n"+
		"        return money;\n"+
		"    }\n"+
		"\n"+
		"    Money plus(Money other) {\n"+
		"        if (!currency.equals(other.currency)) {\n"+
		"            throw new IllegalArgumentException(currency);\n"+
		"        }\n"+
		"        return ofMinor(minor + other.minor, currency);\n"+
		"    }\n"+
		"\n"+
		"    int major() {\n"+
		"        return minor / 100;\n"+
		"    }\n")
}

func demoController(after bool) string {
	var b strings.Builder
	b.WriteString("    private final OrderService orders;\n")
	b.WriteString("    private final PaymentGateway gateway;\n\n")
	for i := 1; i <= 18; i++ {
		fmt.Fprintf(&b, "    String trace%d(String id) {\n        return id + \"-%d\";\n    }\n\n", i, i)
	}
	if after {
		b.WriteString("    Receipt checkout(Order order) {\n")
		b.WriteString("        inventory.reserve(order);\n")
		b.WriteString("        int minor = order.totalMinor();\n")
		b.WriteString("        minor = tax.gross(minor);\n")
		b.WriteString("        minor = discount.apply(minor);\n")
		b.WriteString("        gateway.charge(order.id, minor, order.currency);\n")
		b.WriteString("        order.total = minor;\n")
		b.WriteString("        orders.save(order);\n")
		b.WriteString("        Receipt receipt = Receipt.from(order);\n")
		b.WriteString("        mailer.send(receipt);\n")
		b.WriteString("        return receipt;\n")
		b.WriteString("    }\n\n")
	} else {
		b.WriteString("    void checkout(Order order) {\n")
		b.WriteString("        orders.save(order);\n")
		b.WriteString("    }\n\n")
	}
	for i := 19; i <= 36; i++ {
		fmt.Fprintf(&b, "    String trace%d(String id) {\n        return id + \"-%d\";\n    }\n\n", i, i)
	}
	return demoClass("CheckoutController", b.String())
}

func demoGateway() string {
	var b strings.Builder
	b.WriteString("    void charge(String orderId, int minor, String currency);\n\n")
	b.WriteString("    void refund(String orderId, int minor);\n\n")
	for i := 1; i <= 24; i++ {
		fmt.Fprintf(&b, "    int probe%d() {\n        return %d;\n    }\n\n", i, i)
	}
	return demoClass("PaymentGateway", b.String())
}

func demoInventory(after bool) string {
	var b strings.Builder
	b.WriteString("    private final Map<String, Integer> stock;\n\n")
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&b, "    int level%d(String sku) {\n        return stock.getOrDefault(sku, 0);\n    }\n\n", i)
	}
	if after {
		b.WriteString("    void reserve(Order order) {\n")
		b.WriteString("        for (OrderLine line : order.lines) {\n")
		b.WriteString("            int left = stock.getOrDefault(line.sku, 0) - line.qty;\n")
		b.WriteString("            if (left < 0) {\n")
		b.WriteString("                throw new IllegalStateException(line.sku);\n")
		b.WriteString("            }\n")
		b.WriteString("            stock.put(line.sku, left);\n")
		b.WriteString("        }\n")
		b.WriteString("    }\n\n")
	} else {
		b.WriteString("    void reserve(Order order) {\n")
		b.WriteString("    }\n\n")
	}
	for i := 9; i <= 16; i++ {
		fmt.Fprintf(&b, "    int level%d(String sku) {\n        return stock.getOrDefault(sku, 0);\n    }\n\n", i)
	}
	if after {
		b.WriteString("    void release(Order order) {\n")
		b.WriteString("        for (OrderLine line : order.lines) {\n")
		b.WriteString("            int left = stock.getOrDefault(line.sku, 0) + line.qty;\n")
		b.WriteString("            stock.put(line.sku, left);\n")
		b.WriteString("        }\n")
		b.WriteString("    }\n\n")
	} else {
		b.WriteString("    void release(Order order) {\n")
		b.WriteString("    }\n\n")
	}
	return demoClass("InventoryClient", b.String())
}

func demoRepository(after bool) string {
	body := "    Order find(String id) {\n        return rows.get(id);\n    }\n\n"
	if after {
		body += "    void save(Order order) {\n        rows.put(order.id, order);\n        audit.add(order.id);\n    }\n"
	} else {
		body += "    void save(Order order) {\n        rows.put(order.id, order);\n    }\n"
	}
	return demoClass("OrderRepository", "    private final Map<String, Order> rows;\n    private final List<String> audit;\n\n"+body)
}

func demoReceipt() string {
	var b strings.Builder
	b.WriteString("    String orderId;\n    int totalMinor;\n    String currency;\n    List<String> lines;\n\n")
	b.WriteString("    static Receipt from(Order order) {\n")
	b.WriteString("        Receipt receipt = new Receipt();\n")
	b.WriteString("        receipt.orderId = order.id;\n")
	b.WriteString("        receipt.totalMinor = order.total;\n")
	b.WriteString("        receipt.currency = order.currency;\n")
	b.WriteString("        receipt.lines = new ArrayList<>();\n")
	b.WriteString("        for (OrderLine line : order.lines) {\n")
	b.WriteString("            receipt.lines.add(line.sku + \" x\" + line.qty);\n")
	b.WriteString("        }\n")
	b.WriteString("        return receipt;\n")
	b.WriteString("    }\n\n")
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&b, "    String row%d() {\n        return lines.get(%d);\n    }\n\n", i, i-1)
	}
	return demoClass("Receipt", b.String())
}

func demoMailer() string {
	return demoClass("ReceiptMailer", ""+
		"    void send(Receipt receipt) {\n"+
		"        String body = receipt.orderId + \" \" + receipt.totalMinor + \" \" + receipt.currency;\n"+
		"        for (String line : receipt.lines) {\n"+
		"            body = body + \"\\n\" + line;\n"+
		"        }\n"+
		"        queue.add(body);\n"+
		"    }\n")
}

func demoTax(after bool) string {
	if after {
		return demoClass("TaxCalculator", ""+
			"    int gross(int netMinor) {\n"+
			"        return netMinor + netMinor * 23 / 100;\n"+
			"    }\n")
	}
	return demoClass("TaxCalculator", ""+
		"    int gross(int netMinor) {\n"+
		"        return netMinor;\n"+
		"    }\n")
}

func demoDiscount() string {
	var b strings.Builder
	b.WriteString("    int percent;\n\n")
	b.WriteString("    int apply(int grossMinor) {\n")
	b.WriteString("        return grossMinor - grossMinor * percent / 100;\n")
	b.WriteString("    }\n\n")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(&b, "    int tier%d(int grossMinor) {\n        return grossMinor - grossMinor * %d / 100;\n    }\n\n", i, i)
	}
	return demoClass("DiscountPolicy", b.String())
}

func demoClass(name, body string) string {
	return "package shop.checkout;\n\npublic class " + name + " {\n" + body + "}\n"
}

func demoProvenance(snap review.SnapshotRef, kind review.AuthorKind, status review.ProvenanceStatus) review.Provenance {
	return review.Provenance{
		AuthorKind:    kind,
		AuthorID:      "demo",
		CreatedAt:     time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC),
		SchemaVersion: "1.0",
		Snapshot:      snap,
		Status:        status,
	}
}

func demoRef(snap review.SnapshotRef, side review.Side, path, text string) review.SourceRef {
	return review.SourceRef{
		Snapshot:    snap,
		Side:        side,
		Path:        path,
		ContentHash: sha256Sum([]byte(text)),
	}
}
