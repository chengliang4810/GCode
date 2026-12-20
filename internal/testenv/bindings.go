package testenv

import (
	"go/ast"
	"go/token"
	"go/types"
)

type Variables map[*ast.Ident]*types.Var

func LocalVariables(files *token.FileSet, file *ast.File) Variables {
	// Each control check reads one source file. Missing imports and sibling declarations are expected.
	cfg := types.Config{Error: func(error) {}}
	info := types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	_, _ = cfg.Check(file.Name.Name, files, []*ast.File{file}, &info)
	vars := make(Variables)
	for _, objects := range []map[*ast.Ident]types.Object{info.Defs, info.Uses} {
		for identifier, object := range objects {
			if variable, ok := object.(*types.Var); ok {
				vars[identifier] = variable
			}
		}
	}
	return vars
}
