package deps_test

import (
	"testing"

	_ "github.com/modelcontextprotocol/go-sdk/mcp"
	_ "github.com/santhosh-tekuri/jsonschema/v6"
	_ "github.com/spf13/cobra"
	_ "modernc.org/sqlite"
)

func TestPinnedLibraryImportsCompile(t *testing.T) {}
