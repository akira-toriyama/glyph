module github.com/akira-toriyama/glyph/v8

// Floor is a supported minor (never an EOL pin); `toolchain` names the build
// toolchain. CI leaves GOTOOLCHAIN unset so setup-go reads this file, honors the
// `toolchain` line and pins it; a job-level GOTOOLCHAIN=local up front would make
// setup-go skip the toolchain line and install the bare floor instead.
go 1.26.0

toolchain go1.26.12

require (
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/spf13/cobra v1.10.2
	github.com/spf13/pflag v1.1.0
	go.yaml.in/yaml/v3 v3.0.6
)

require github.com/inconshreveable/mousetrap v1.1.0 // indirect
