package generate

import (
	"bytes"
	"regexp"
)

var (
	goModLine = regexp.MustCompile(`(?m)^module app([ \t\r]*)$`)
	// single-line import: `import "app/x"` or `import alias "app/x"`
	importLine = regexp.MustCompile(`^(import\s+(?:[\w.]+\s+)?)"app(/[^"]*)?"`)
	// spec inside an import ( ... ) block
	blockSpec = regexp.MustCompile(`^(\s*(?:[\w.]+\s+)?)"app(/[^"]*)?"`)
	envName   = regexp.MustCompile(`(?m)^APP_NAME=.*$`)
	pkgName   = regexp.MustCompile(`"name"(\s*):(\s*)"[^"]*"`)
)

// RewriteGoMod replaces only the `module app` line.
func RewriteGoMod(src []byte, module string) []byte {
	loc := goModLine.FindSubmatchIndex(src)
	if loc == nil {
		return src
	}
	out := append([]byte{}, src[:loc[0]]...)
	out = append(out, "module "...)
	out = append(out, module...)
	out = append(out, src[loc[2]:loc[3]]...)
	return append(out, src[loc[1]:]...)
}

// RewriteImports rewrites import specs `"app"` / `"app/..."` in Go or templ
// source. Strings and comments outside import declarations are untouched.
func RewriteImports(src []byte, module string) []byte {
	lines := bytes.Split(src, []byte("\n"))
	inBlock := false
	for i, l := range lines {
		trimmed := bytes.TrimSpace(l)
		switch {
		case inBlock:
			if bytes.HasPrefix(trimmed, []byte(")")) {
				inBlock = false
				continue
			}
			lines[i] = subImport(blockSpec, l, module)
		case bytes.HasPrefix(l, []byte("import (")):
			inBlock = !bytes.Contains(l, []byte(")"))
		case bytes.HasPrefix(l, []byte("import ")):
			lines[i] = subImport(importLine, l, module)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

func subImport(re *regexp.Regexp, line []byte, module string) []byte {
	m := re.FindSubmatchIndex(line)
	if m == nil {
		return line
	}
	out := append([]byte{}, line[:m[3]]...) // through the prefix group
	out = append(out, '"')
	out = append(out, module...)
	if m[4] >= 0 {
		out = append(out, line[m[4]:m[5]]...)
	}
	out = append(out, '"')
	return append(out, line[m[1]:]...)
}

func rewriteEnvExample(src []byte, appName string) []byte {
	return envName.ReplaceAllLiteral(src, []byte("APP_NAME="+appName))
}

// rewritePackageJSON replaces the value of the first "name" key.
func rewritePackageJSON(src []byte, appName string) []byte {
	done := false
	return pkgName.ReplaceAllFunc(src, func(m []byte) []byte {
		if done {
			return m
		}
		done = true
		sub := pkgName.FindSubmatch(m)
		return []byte(`"name"` + string(sub[1]) + ":" + string(sub[2]) + `"` + appName + `"`)
	})
}
