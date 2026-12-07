package syntax

import _ "embed"

//go:embed grammars/wasitter-java.wasm
var javaGrammarWASM []byte

func registerBuiltins(r *Registry) {
	if err := r.Register(GrammarSpec{
		Name:       "java",
		Extensions: []string{".java"},
		WASM:       javaGrammarWASM,
		ExportName: "java",
	}); err != nil {
		panic(err)
	}
}
