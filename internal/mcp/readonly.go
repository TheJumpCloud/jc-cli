package mcp

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Read-only mode lists only tools that read.
//
// "Is this tool a write?" used to be answered by about 170 scattered checks
// inside handlers, so an assistant in read-only mode was offered every delete
// and erase tool and learned they were blocked only by calling them. Now the
// answer is one list: every tool the server can register is named in exactly
// one of readTools or writeTools (readonly_tools.go).
//
// The classification fails closed. Read-only mode lists a tool only if it is in
// readTools, so a new tool nobody classified is hidden, and
// TestReadOnly_EveryToolIsClassified fails and names it until someone decides.
// Classify by what the tool can do, not by its name or HTTP method: some reads
// are POSTs (searches, Directory Insights queries, report requests).
//
// The per-handler read-only checks stay as a second line of defence.

// isReadTool reports whether the tool is classified as a read.
func isReadTool(name string) bool { return readTools[name] }

// shouldRegister reports whether a tool is registered on this server: the
// allow/block lists admit it, and, in read-only mode, it is a read. A write
// tool hidden by read-only mode is remembered so a call to it by name is
// refused with a read-only error instead of "unknown tool".
func (s *Server) shouldRegister(name string) bool {
	if !s.toolFilter.isAllowed(name) {
		return false
	}
	if s.readOnly && !isReadTool(name) {
		if s.hiddenWrites == nil {
			s.hiddenWrites = map[string]bool{}
		}
		s.hiddenWrites[name] = true
		return false
	}
	return true
}

// hiddenWriteRefusal is the error for a call to a tool read-only mode hides.
func hiddenWriteRefusal(tool string) *mcp.CallToolResult {
	return errorResult(fmt.Sprintf("server is in read-only mode; %s is a write tool and is not available (restart without --read-only to use it)", tool))
}

// readOnlyMiddleware answers tools/call for a hidden write tool with a
// read-only error that names the tool; the call never reaches a handler.
func (s *Server) readOnlyMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/call" {
			if cr, ok := req.(*mcp.CallToolRequest); ok && cr.Params != nil && s.hiddenWrites[cr.Params.Name] {
				s.auditLog.log(cr.Params.Name, cr.Params.Arguments, false, "refused: server is in read-only mode")
				return hiddenWriteRefusal(cr.Params.Name), nil
			}
		}
		return next(ctx, method, req)
	}
}
