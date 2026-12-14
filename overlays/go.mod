// The overlays are file trees goknox copies onto a generated app, not Go
// code of goknox's own. Their .go files import the generated app's packages
// (app/...), so this go.mod keeps them out of the goknox module: without it
// `go test ./...` and `go vet ./...` at the repository root try to build
// them. It sits above every overlay prefix, so generate never extracts it.
module overlays

go 1.26.0
