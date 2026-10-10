//go:build cgo

package java

import _ "embed"

//go:embed queries/index.scm
var indexQuerySource string
