// Package modelcall defines an analyzer that keeps one way to the AI models
// (ADR-012-E8, E8-7). Package internal/ai/agent checks the customer's AI
// settings before every model call, so nothing else may make one.
//
// It reports, outside _test.go files:
//   - a Chat method that takes a model.ChatRequest, called or taken as a value,
//     on the Provider interface or on any other type, outside internal/ai/agent;
//   - an import of an adapter, internal/ai/model/openaicompat or
//     internal/ai/a2a, outside internal/ai/agent and cmd/.
//
// Exempt by name: internal/ai/model/contracttest, the adapters' shared tests.
package modelcall

import (
	"go/ast"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
)

const (
	modulePath = "github.com/Navaladi2019/TicketingSystem/"
	caller     = modulePath + "internal/ai/agent"
	tests      = modulePath + "internal/ai/model/contracttest"
	modelPkg   = modulePath + "internal/ai/model"
)

var adapters = map[string]bool{modelPkg + "/openaicompat": true, modulePath + "internal/ai/a2a": true}

// Analyzer reports model calls and adapter imports outside internal/ai/agent.
var Analyzer = &analysis.Analyzer{
	Name: "modelcall",
	Doc:  "reports a model call (Provider.Chat) outside internal/ai/agent, and an import of a model adapter outside it and cmd/: that package checks the customer's AI settings before every call (ADR-012-E8)",
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	path := strings.TrimSuffix(pass.Pkg.Path(), "_test")
	if path == caller || path == tests {
		return nil, nil
	}
	for _, f := range pass.Files {
		if strings.HasSuffix(pass.Fset.File(f.Pos()).Name(), "_test.go") {
			continue
		}
		if !strings.HasPrefix(path, modulePath+"cmd/") {
			for _, i := range f.Imports {
				if p, _ := strconv.Unquote(i.Path.Value); adapters[p] {
					pass.Reportf(i.Pos(), "import of a model adapter outside internal/ai/agent and cmd/: only internal/ai/agent may call a model (ADR-012-E8)")
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && isChat(pass.TypesInfo.Uses[id]) {
				pass.Reportf(id.Pos(), "model call outside internal/ai/agent, which checks the customer's AI settings before every call (ADR-012-E8)")
			}
			return true
		})
	}
	return nil, nil
}

// isChat reports whether o is a method Chat that takes a model.ChatRequest.
func isChat(o types.Object) bool {
	fn, ok := o.(*types.Func)
	if !ok || fn.Name() != "Chat" || fn.Signature().Recv() == nil {
		return false
	}
	for v := range fn.Signature().Params().Variables() {
		if named, ok := types.Unalias(v.Type()).(*types.Named); ok {
			if t := named.Obj(); t.Name() == "ChatRequest" && t.Pkg() != nil && t.Pkg().Path() == modelPkg {
				return true
			}
		}
	}
	return false
}
