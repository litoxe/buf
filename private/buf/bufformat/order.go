// Copyright 2020-2026 Buf Technologies, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package bufformat

import (
	"strings"

	"github.com/bufbuild/protocompile/experimental/ast"
	"github.com/bufbuild/protocompile/experimental/seq"
)

type topLevelDecl struct {
	prefix    string
	isService bool
}

// orderServicesBeforeTypes moves the rendered top-level service declarations
// ahead of the other type declarations in formatted output.
//
// The formatter already canonicalizes syntax, edition, package, imports and
// options into the leading header and emits the remaining declarations in
// source order. Reordering is therefore done on the rendered blocks: the
// printer owns every layout decision, while this pass only permutes complete
// blocks so that comments attached to a declaration travel with it. The
// permutation is stable within each group, and a second formatting pass is a
// no-op because the services are already first.
func orderServicesBeforeTypes(out string, file *ast.File) string {
	var decls []topLevelDecl
	for decl := range seq.Values(file.Decls()) {
		if !isBodyDecl(decl) {
			continue
		}
		prefix := declLinePrefix(decl)
		if prefix == "" {
			continue
		}
		decls = append(decls, topLevelDecl{
			prefix:    prefix,
			isService: isServiceDecl(decl),
		})
	}
	serviceCount := 0
	for _, decl := range decls {
		if decl.isService {
			serviceCount++
		}
	}
	if serviceCount == 0 || serviceCount == len(decls) {
		return out
	}

	lines := strings.SplitAfter(out, "\n")
	starts := make([]int, 0, len(decls))
	searchFrom := 0
	inBlockComment := false
	for _, decl := range decls {
		start := -1
		for i := searchFrom; i < len(lines); i++ {
			line := strings.TrimSuffix(lines[i], "\n")
			if inBlockComment {
				if strings.Contains(line, "*/") {
					inBlockComment = false
				}
				continue
			}
			if strings.HasPrefix(line, "/*") && !strings.Contains(line, "*/") {
				inBlockComment = true
				continue
			}
			if startsWithDecl(line, decl.prefix) {
				start = i
				break
			}
		}
		if start < 0 {
			return out
		}
		starts = append(starts, start)
		searchFrom = start + 1
	}

	end := len(lines)
	for end > 0 && (isBlankLine(lines[end-1]) || isCommentLine(lines[end-1])) {
		end--
	}
	if end <= starts[len(starts)-1] {
		return out
	}

	// Compute each block's start by walking back over the comments that lead
	// into its declaration, but never past the previous declaration's start.
	// Otherwise comments belonging to the first declaration would be counted
	// twice, once in the header and once in the block.
	blockStarts := make([]int, len(decls))
	for i, start := range starts {
		blockStart := start
		limit := 0
		if i > 0 {
			limit = starts[i-1]
		}
		for blockStart > limit && isCommentLine(lines[blockStart-1]) {
			blockStart--
		}
		if blockStart > limit && isBlankLine(lines[blockStart-1]) {
			blockStart--
		}
		blockStarts[i] = blockStart
	}

	blocks := make([]string, len(decls))
	for i, blockStart := range blockStarts {
		blockEnd := end
		if i+1 < len(blockStarts) {
			blockEnd = blockStarts[i+1]
		}
		blocks[i] = strings.Join(lines[blockStart:blockEnd], "")
	}

	var builder strings.Builder
	builder.WriteString(strings.Join(lines[:blockStarts[0]], ""))
	writeReordered(&builder, blocks, decls, true)
	writeReordered(&builder, blocks, decls, false)
	builder.WriteString(strings.Join(lines[end:], ""))
	return builder.String()
}

func writeReordered(builder *strings.Builder, blocks []string, decls []topLevelDecl, services bool) {
	for i, decl := range decls {
		if decl.isService == services {
			builder.WriteString(blocks[i])
		}
	}
}

func startsWithDecl(line string, prefix string) bool {
	if prefix == "" || !strings.HasPrefix(line, prefix) {
		return false
	}
	rest := line[len(prefix):]
	return rest == "" || rest[0] == ' ' || rest[0] == '{' || rest[0] == ';'
}

func isBlankLine(line string) bool {
	return strings.TrimSpace(line) == ""
}

func isCommentLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "//") ||
		strings.HasPrefix(trimmed, "/*") ||
		strings.HasPrefix(trimmed, "*") ||
		strings.HasSuffix(trimmed, "*/")
}

// declLinePrefix returns the leading keyword of a rendered top-level
// declaration, which is used to locate its block in the formatted output.
// Matching on the keyword covers forms with inline comments between the
// keyword and the declaration name.
func declLinePrefix(decl ast.DeclAny) string {
	def := decl.AsDef()
	if def.IsZero() {
		return ""
	}
	switch def.Classify() {
	case ast.DefKindMessage:
		return "message"
	case ast.DefKindEnum:
		return "enum"
	case ast.DefKindService:
		return "service"
	case ast.DefKindExtend:
		return "extend"
	default:
		return ""
	}
}

func isBodyDecl(decl ast.DeclAny) bool {
	switch decl.Kind() {
	case ast.DeclKindSyntax, ast.DeclKindPackage, ast.DeclKindImport:
		return false
	case ast.DeclKindDef:
		return decl.AsDef().Classify() != ast.DefKindOption
	default:
		return true
	}
}

func isServiceDecl(decl ast.DeclAny) bool {
	def := decl.AsDef()
	return !def.IsZero() && def.Classify() == ast.DefKindService
}
