// Package mcptool is the nlink-jp MCP servers' tool conventions in one place
// (organization ADR-031): tools registered with a Go type for their
// arguments, which are decoded and checked against the schema before the
// handler runs; structured tool errors; results; and the call's _meta. The
// protocol underneath is github.com/nlink-jp/mcp's server.ToolServer.
//
// Subpackages: workdir (the work directory over nlink-jp/pathguard), serve
// (stdio, signals, the shutdown phase), job (check_job), tooltest (test
// helpers). The design is docs/ja/design.ja.md (Japanese is the source).
package mcptool
