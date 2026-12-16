module fillmore-labs.com/vetconfig

go 1.26.0

require (
	github.com/goccy/go-yaml v1.19.2
	github.com/google/go-cmp v0.7.0
	golang.org/x/mod v0.44.0
	golang.org/x/tools v0.54.0
)

require golang.org/x/sync v0.25.0 // indirect

tool (
	fillmore-labs.com/vetconfig
	golang.org/x/tools/cmd/stringer
)
