package java

import (
	"regexp"
	"slices"
	"strings"

	"github.com/jedrz/changegraph/internal/review"
	"github.com/jedrz/changegraph/internal/source"
)

// DetectContracts collects HTTP and Kafka contract facts from an indexed catalog.
// The detector performs no I/O.
func DetectContracts(catalog source.Catalog, dependencies source.DependencyIndex) source.FactBatch {
	jc, _ := catalog.(*Catalog)
	snap := dependencies.Snapshot
	if jc != nil {
		snap = jc.Snapshot
	}
	batch := source.FactBatch{Snapshot: snap}
	if jc == nil {
		return batch
	}

	unresolved := unresolvedNames(dependencies)
	typesBySimple := make(map[string][]typeOnSide)
	for _, file := range jc.Files() {
		for _, sym := range file.Symbols {
			if sym.Kind != SymbolKindType {
				continue
			}
			typesBySimple[sym.Name] = append(typesBySimple[sym.Name], typeOnSide{
				Symbol: sym,
				Body:   file.Bytes,
			})
		}
	}

	var facts []source.Fact
	for _, file := range jc.Files() {
		if len(file.Bytes) == 0 {
			continue
		}
		classPrefix := classRequestMapping(file.Bytes)
		for _, sym := range file.Symbols {
			if sym.Kind != SymbolKindMethod {
				continue
			}
			ref := symbolRef(jc.Snapshot, file.ContentHash, sym)
			subject := string(sym.ID)

			if route, ok := methodHTTPMapping(file.Bytes, sym.StartLine, classPrefix); ok {
				facts = append(facts, source.Fact{
					Type:       "java.contract",
					Kind:       "route",
					Subject:    subject,
					Value:      source.FactValue{Type: "http", Text: route},
					SourceRefs: []review.SourceRef{ref},
					Certainty:  source.CertaintyFact,
				})
				reqType, respType := endpointTypes(file.Bytes, sym.StartLine, sym.Name)
				sig := endpointSignature(reqType, respType)
				if sig != "" {
					facts = append(facts, source.Fact{
						Type:       "java.contract",
						Kind:       "signature",
						Subject:    subject,
						Value:      source.FactValue{Type: "endpoint", Text: sig},
						SourceRefs: []review.SourceRef{ref},
						Certainty:  source.CertaintyFact,
					})
					for _, dto := range []string{reqType, respType} {
						facts = emitDTOFields(facts, jc, typesBySimple, dto, sym.Side, ref, subject)
					}
				}
			}

			if topic, ok := kafkaListenerTopic(file.Bytes, sym.StartLine); ok {
				facts = append(facts, source.Fact{
					Type:       "java.contract",
					Kind:       "consumer",
					Subject:    subject,
					Value:      source.FactValue{Type: "topic", Text: topic},
					SourceRefs: []review.SourceRef{ref},
					Certainty:  source.CertaintyFact,
				})
				payload := kafkaPayloadType(file.Bytes, sym.StartLine)
				certainty := payloadCertainty(payload, typesBySimple, unresolved, sym.Side)
				facts = append(facts, source.Fact{
					Type:       "java.contract",
					Kind:       "event",
					Subject:    subject,
					Value:      source.FactValue{Type: "kafka", Text: topic + " payload=" + payload},
					SourceRefs: []review.SourceRef{ref},
					Certainty:  certainty,
				})
				if certainty == source.CertaintyUnknown {
					facts = append(facts, source.Fact{
						Type:       "java.contract",
						Kind:       "unresolved",
						Subject:    subject,
						Value:      source.FactValue{Type: "consumer", Text: payload},
						SourceRefs: []review.SourceRef{ref},
						Certainty:  source.CertaintyUnknown,
					})
				} else {
					facts = emitDTOFields(facts, jc, typesBySimple, payload, sym.Side, ref, subject)
				}
			}

			if topic, ok := kafkaProducerTopic(file.Bytes, sym.StartLine); ok {
				facts = append(facts, source.Fact{
					Type:       "java.contract",
					Kind:       "producer",
					Subject:    subject,
					Value:      source.FactValue{Type: "topic", Text: topic},
					SourceRefs: []review.SourceRef{ref},
					Certainty:  source.CertaintyFact,
				})
			}
		}
	}

	facts = append(facts, compatibilityFacts(jc, typesBySimple)...)
	slices.SortFunc(facts, func(a, b source.Fact) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := strings.Compare(a.Subject, b.Subject); c != 0 {
			return c
		}
		if c := strings.Compare(a.Value.Type, b.Value.Type); c != 0 {
			return c
		}
		return strings.Compare(a.Value.Text, b.Value.Text)
	})
	batch.Facts = facts
	return batch
}

type typeOnSide struct {
	Symbol Symbol
	Body   []byte
}

var (
	httpMappingLine     = regexp.MustCompile(`@(Get|Post|Put|Delete|Patch)Mapping\s*\([^)]*["']([^"']+)["']`)
	requestMappingPath  = regexp.MustCompile(`@RequestMapping\s*\([^)]*["']([^"']+)["']`)
	requestMappingVerb  = regexp.MustCompile(`@RequestMapping\s*\([^)]*method\s*=\s*RequestMethod\.([A-Z]+)`)
	kafkaListenerTopics = regexp.MustCompile(`@KafkaListener\s*\([^)]*topics\s*=\s*["']([^"']+)["']`)
	kafkaSendToTopic    = regexp.MustCompile(`@SendTo\s*\(\s*["']([^"']+)["']`)
	methodHeader        = regexp.MustCompile(`(?:public|protected|private)\s+([\w.<>,\s]+?)\s+(\w+)\s*\(([^)]*)\)`)
	recordField         = regexp.MustCompile(`\b([A-Za-z_][\w]*)\s+([A-Za-z_]\w*)\s*[,;]`)
)

func classRequestMapping(body []byte) string {
	lines := strings.Split(string(body), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "public ") || strings.HasPrefix(line, "class ") {
			break
		}
		if m := requestMappingPath.FindStringSubmatch(line); len(m) > 1 {
			return m[1]
		}
	}
	return ""
}

func methodHTTPMapping(body []byte, methodLine int, classPrefix string) (string, bool) {
	lines := strings.Split(string(body), "\n")
	if methodLine <= 0 || methodLine > len(lines) {
		return "", false
	}
	var verb, path string
	for i := methodLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "@") {
			break
		}
		if m := httpMappingLine.FindStringSubmatch(line); len(m) > 2 {
			verb = strings.ToUpper(m[1])
			path = m[2]
			break
		}
		if m := requestMappingPath.FindStringSubmatch(line); len(m) > 1 {
			path = m[1]
		}
		if m := requestMappingVerb.FindStringSubmatch(line); len(m) > 1 {
			verb = m[1]
		}
	}
	if path == "" && verb == "" {
		return "", false
	}
	if verb == "" {
		verb = "GET"
	}
	full := joinPath(classPrefix, path)
	return verb + " " + full, true
}

func joinPath(prefix, path string) string {
	if prefix == "" {
		return path
	}
	if path == "" {
		return prefix
	}
	if strings.HasSuffix(prefix, "/") && strings.HasPrefix(path, "/") {
		return prefix + strings.TrimPrefix(path, "/")
	}
	if !strings.HasSuffix(prefix, "/") && !strings.HasPrefix(path, "/") {
		return prefix + "/" + path
	}
	return prefix + path
}

func endpointTypes(body []byte, methodLine int, methodName string) (req, resp string) {
	lines := strings.Split(string(body), "\n")
	if methodLine <= 0 || methodLine > len(lines) {
		return "", ""
	}
	for i := methodLine - 1; i < len(lines) && i < methodLine+2; i++ {
		if m := methodHeader.FindStringSubmatch(lines[i]); len(m) > 3 && m[2] == methodName {
			resp = simpleTypeName(strings.TrimSpace(m[1]))
			req = firstParamType(m[3])
			return req, resp
		}
	}
	return "", ""
}

func firstParamType(params string) string {
	params = strings.TrimSpace(params)
	if params == "" {
		return ""
	}
	part := strings.TrimSpace(strings.Split(params, ",")[0])
	fields := strings.Fields(part)
	if len(fields) == 0 {
		return ""
	}
	return simpleTypeName(fields[0])
}

func simpleTypeName(t string) string {
	t = strings.TrimSpace(t)
	if t == "" || t == "void" {
		return ""
	}
	if idx := strings.LastIndex(t, "."); idx >= 0 {
		t = t[idx+1:]
	}
	if idx := strings.Index(t, "<"); idx >= 0 {
		t = t[:idx]
	}
	return t
}

func endpointSignature(req, resp string) string {
	if req == "" && resp == "" {
		return ""
	}
	if req == "" {
		return "->" + resp
	}
	if resp == "" {
		return req + "->"
	}
	return req + "->" + resp
}

func kafkaListenerTopic(body []byte, methodLine int) (string, bool) {
	lines := strings.Split(string(body), "\n")
	if methodLine <= 0 || methodLine > len(lines) {
		return "", false
	}
	for i := methodLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "@") {
			break
		}
		if m := kafkaListenerTopics.FindStringSubmatch(line); len(m) > 1 {
			return m[1], true
		}
	}
	return "", false
}

func kafkaProducerTopic(body []byte, methodLine int) (string, bool) {
	lines := strings.Split(string(body), "\n")
	if methodLine <= 0 || methodLine > len(lines) {
		return "", false
	}
	for i := methodLine - 2; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "@") {
			break
		}
		if m := kafkaSendToTopic.FindStringSubmatch(line); len(m) > 1 {
			return m[1], true
		}
	}
	return "", false
}

func kafkaPayloadType(body []byte, methodLine int) string {
	lines := strings.Split(string(body), "\n")
	if methodLine <= 0 || methodLine > len(lines) {
		return ""
	}
	for i := methodLine - 1; i < len(lines) && i < methodLine+2; i++ {
		if m := methodHeader.FindStringSubmatch(lines[i]); len(m) > 3 {
			return firstParamType(m[3])
		}
	}
	return ""
}

func payloadCertainty(payload string, types map[string][]typeOnSide, unresolved map[string]struct{}, side review.Side) source.Certainty {
	if payload == "" {
		return source.CertaintyUnknown
	}
	if _, ok := unresolved[payload]; ok {
		return source.CertaintyUnknown
	}
	for _, t := range types[payload] {
		if t.Symbol.Side == side {
			return source.CertaintyFact
		}
	}
	return source.CertaintyUnknown
}

func typeFieldNames(body []byte) []string {
	var fields []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, " static ") {
			continue
		}
		if m := recordField.FindStringSubmatch(line); len(m) > 2 {
			name := m[2]
			if name != "class" && name != "interface" {
				fields = append(fields, name)
			}
		}
	}
	slices.Sort(fields)
	return fields
}

func emitDTOFields(facts []source.Fact, _ *Catalog, types map[string][]typeOnSide, typeName string, side review.Side, ref review.SourceRef, subject string) []source.Fact {
	if typeName == "" {
		return facts
	}
	for _, t := range types[typeName] {
		if t.Symbol.Side != side {
			continue
		}
		fields := strings.Join(typeFieldNames(t.Body), ",")
		if fields == "" {
			continue
		}
		facts = append(facts, source.Fact{
			Type:       "java.contract",
			Kind:       "signature",
			Subject:    subject,
			Value:      source.FactValue{Type: "dto_field", Text: string(side) + ":" + typeName + "=" + fields},
			SourceRefs: []review.SourceRef{ref},
			Certainty:  source.CertaintyFact,
		})
	}
	return facts
}

func compatibilityFacts(_ *Catalog, types map[string][]typeOnSide) []source.Fact {
	seen := make(map[string]struct{})
	var out []source.Fact
	for typeName, variants := range types {
		baseFields := ""
		headFields := ""
		for _, v := range variants {
			fields := strings.Join(typeFieldNames(v.Body), ",")
			switch v.Symbol.Side {
			case review.SideBase:
				baseFields = fields
			case review.SideHead:
				headFields = fields
			}
		}
		if baseFields == "" || headFields == "" || baseFields == headFields {
			continue
		}
		key := typeName + "|" + baseFields + "|" + headFields
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		subject := string(review.SymbolID("dto:" + typeName))
		out = append(out, source.Fact{
			Type:    "java.contract",
			Kind:    "signature",
			Subject: subject,
			Value: source.FactValue{
				Type: "dto_field",
				Text: "base:" + typeName + "=" + baseFields + "|head:" + typeName + "=" + headFields,
			},
			Certainty: source.CertaintyFact,
		})
		compat := source.CertaintyFact
		compatText := "compatible"
		if len(strings.Split(baseFields, ",")) == len(strings.Split(headFields, ",")) {
			compat = source.CertaintyUnknown
			compatText = "rename"
		}
		out = append(out, source.Fact{
			Type:      "java.contract",
			Kind:      "signature",
			Subject:   subject,
			Value:     source.FactValue{Type: "compatibility", Text: compatText},
			Certainty: compat,
		})
	}
	return out
}
