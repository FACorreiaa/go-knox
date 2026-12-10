package generate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	goModLine = regexp.MustCompile(`(?m)^module app([ \t\r]*)$`)
	// single-line import: `import "app/x"` or `import alias "app/x"`
	importLine = regexp.MustCompile(`^(import\s+(?:[\w.]+\s+)?)"app(/[^"]*)?"`)
	// spec inside an import ( ... ) block
	blockSpec = regexp.MustCompile(`^(\s*(?:[\w.]+\s+)?)"app(/[^"]*)?"`)
	envName   = regexp.MustCompile(`(?m)^APP_NAME=.*$`)
	pkgName   = regexp.MustCompile(`"name"(\s*):(\s*)"(?:[^"\\]|\\.)*"`)
	// the template's own name in package-lock.json: top level and packages[""]
	lockName = regexp.MustCompile(`"name"(\s*):(\s*)"app"`)
	envPlain = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	npmBad   = regexp.MustCompile(`[^a-z0-9._~-]+`)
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

// CheckAppName rejects names that cannot be written to .env.example so that
// both godotenv and docker compose read them back unchanged.
func CheckAppName(name string) error {
	if err := checkAppNameReason(name); err != nil {
		return fmt.Errorf("invalid app name %q: %w", name, err)
	}
	return nil
}

func checkAppNameReason(name string) error {
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return errors.New("contains a control character")
	}
	// Single quotes are literal in both parsers. A name with a ' needs double
	// quotes, and godotenv 1.5 mis-parses a double-quoted value whose last
	// character is an escaped " or \.
	if strings.Contains(name, "'") && (strings.HasSuffix(name, `"`) || strings.HasSuffix(name, `\`)) {
		return errors.New(`contains ' and ends with " or \, which .env cannot hold`)
	}
	// Without a ', a trailing \ is still rejected: the name is written
	// single-quoted and does not round-trip.
	if strings.HasSuffix(name, `\`) {
		return errors.New(`ends with \, which .env cannot hold`)
	}
	return nil
}

// envValue renders name as a .env value: bare when plain, single-quoted
// (literal: no escapes, no $ expansion) otherwise, and double-quoted with \,
// " and $ escaped only when it contains a '. See CheckAppName.
func envValue(name string) string {
	switch {
	case envPlain.MatchString(name):
		return name
	case !strings.Contains(name, "'"):
		return "'" + name + "'"
	default:
		r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`)
		return `"` + r.Replace(name) + `"`
	}
}

func rewriteEnvExample(src []byte, appName string) []byte {
	return envName.ReplaceAllLiteral(src, []byte("APP_NAME="+envValue(appName)))
}

// npmName turns an app name into a valid npm package name: lowercase,
// only [a-z0-9._~-], no leading . or _, at most 214 characters, "app" if
// nothing is left.
func npmName(appName string) string {
	n := npmBad.ReplaceAllString(strings.ToLower(appName), "-")
	n = strings.TrimLeft(n, "._-")
	if len(n) > 214 {
		n = n[:214]
	}
	n = strings.TrimRight(n, "._-")
	if n == "" {
		return "app"
	}
	return n
}

// jsonString is s as a JSON string literal.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// rewritePackageJSON replaces the value of the first "name" key (the
// template's top-level one) with the npm form of appName.
func rewritePackageJSON(src []byte, appName string) []byte {
	loc := pkgName.FindSubmatchIndex(src)
	if loc == nil {
		return src
	}
	out := append([]byte{}, src[:loc[0]]...)
	out = append(out, `"name"`...)
	out = append(out, src[loc[2]:loc[3]]...)
	out = append(out, ':')
	out = append(out, src[loc[4]:loc[5]]...)
	out = append(out, jsonString(npmName(appName))...)
	return append(out, src[loc[1]:]...)
}

// rewritePackageLock replaces the template's root package name ("app", at the
// top level and in packages[""]) with the npm form of appName. Dependencies
// never carry that name, so their "name" keys are untouched.
func rewritePackageLock(src []byte, appName string) []byte {
	name := jsonString(npmName(appName))
	return lockName.ReplaceAll(src, []byte(`"name"${1}:${2}`+strings.ReplaceAll(name, "$", "$$")))
}

// rewriteReadme replaces a leading "# title" line with "# appName".
func rewriteReadme(src []byte, appName string) []byte {
	if !bytes.HasPrefix(src, []byte("# ")) {
		return src
	}
	rest := []byte{}
	if i := bytes.IndexByte(src, '\n'); i >= 0 {
		rest = src[i:]
	}
	return append([]byte("# "+appName), rest...)
}
