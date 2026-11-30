module github.com/aaronshaf/jk

go 1.23.0

require (
	github.com/spf13/cobra v1.10.2
	golang.org/x/term v0.30.0
)

require (
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/spf13/pflag v1.0.9 // indirect
	golang.org/x/sys v0.31.0 // indirect
)

retract (
	v1.0.1 // superseded by v1.0.2, which has rewritten history
	v1.0.0 // superseded by v1.0.2, which has rewritten history
)
