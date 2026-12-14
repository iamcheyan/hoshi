package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
)

func mcpConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hoshi", "mcp.json"), nil
}

func runMCP(args []string, out, stderr io.Writer) int {
	path, err := mcpConfigPath()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Usage: hoshi mcp list | login NAME | add NAME -- COMMAND [ARGS...] | add NAME --url URL | remove NAME | enable NAME | disable NAME | exposure NAME direct|deferred|hidden")
		return 2
	}
	if args[0] == "login" {
		if len(args) != 2 || !mcpName.MatchString(args[1]) {
			fmt.Fprintln(stderr, "Usage: hoshi mcp login NAME")
			return 2
		}
		return mcpLogin(path, args[1], out, stderr)
	}
	if args[0] == "list" && len(args) == 1 {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		cwd, _ := os.Getwd()
		cfg := readMCPConfig(path, cwd, func(error) {})
		var problems []error
		m := loadMCP(ctx, path, cwd, func(err error) { problems = append(problems, err) })
		if len(cfg.Servers) == 0 && len(problems) == 0 {
			fmt.Fprintln(out, "No MCP servers configured.")
			return 0
		}
		defer m.Close()
		names := make([]string, 0, len(cfg.Servers))
		for name := range cfg.Servers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			var c mcpServerConfig
			_ = json.Unmarshal(cfg.Servers[name], &c)
			state := "connected"
			if c.Enabled != nil && !*c.Enabled {
				state = "disabled"
			} else if c.Exposure == "hidden" && len(c.ToolExposure) == 0 {
				state = "hidden"
			}
			for _, e := range problems {
				if strings.HasPrefix(e.Error(), "MCP "+name+":") {
					state = "error"
				}
			}
			count := 0
			prefix := "mcp__" + strings.ReplaceAll(name, "-", "_") + "__"
			for n := range m.tools {
				if strings.HasPrefix(n, prefix) {
					count++
				}
			}
			exposure := c.Exposure
			if exposure == "" {
				exposure = "direct"
			}
			fmt.Fprintf(out, "%s: %s · %d tools · exposure %s · merged config\n", name, state, count, exposure)
		}
		for _, e := range problems {
			fmt.Fprintln(stderr, e)
		}
		if len(problems) > 0 || ctx.Err() != nil {
			return 1
		}
		return 0
	}
	if len(args) < 2 || !mcpName.MatchString(args[1]) {
		fmt.Fprintln(stderr, "MCP: invalid arguments or server name")
		return 2
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(stderr, "MCP: cannot read config")
		return 1
	}
	root := map[string]json.RawMessage{}
	if len(data) > 0 && json.Unmarshal(data, &root) != nil {
		fmt.Fprintln(stderr, "MCP: invalid config")
		return 1
	}
	if root == nil {
		fmt.Fprintln(stderr, "MCP: invalid config")
		return 1
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := root["mcpServers"]; ok && (json.Unmarshal(raw, &servers) != nil || servers == nil) {
		fmt.Fprintln(stderr, "MCP: invalid servers")
		return 1
	}
	name := args[1]
	switch args[0] {
	case "add":
		if _, ok := servers[name]; ok {
			fmt.Fprintln(stderr, "MCP: server already exists")
			return 1
		}
		for n := range servers {
			if strings.ReplaceAll(n, "-", "_") == strings.ReplaceAll(name, "-", "_") {
				fmt.Fprintln(stderr, "MCP: server name collision")
				return 1
			}
		}
		var c mcpServerConfig
		if len(args) == 4 && args[2] == "--url" {
			c.URL = args[3]
			if !strings.HasPrefix(c.URL, "https://") && !strings.HasPrefix(c.URL, "http://") {
				fmt.Fprintln(stderr, "MCP: invalid URL")
				return 2
			}
		} else if len(args) >= 4 && args[2] == "--" {
			c.Command = args[3]
			c.Args = args[4:]
		} else {
			fmt.Fprintln(stderr, "MCP: invalid add arguments")
			return 2
		}
		servers[name], _ = json.Marshal(c)
	case "remove":
		if len(args) != 2 {
			return 2
		}
		if _, ok := servers[name]; !ok {
			fmt.Fprintln(stderr, "MCP: unknown server")
			return 1
		}
		delete(servers, name)
	case "enable", "disable", "exposure":
		if (args[0] == "exposure" && (len(args) != 3 || (args[2] != "direct" && args[2] != "deferred" && args[2] != "hidden"))) || (args[0] != "exposure" && len(args) != 2) {
			fmt.Fprintln(stderr, "MCP: invalid management arguments (exposure must be direct, deferred or hidden)")
			return 2
		}
		raw, ok := servers[name]
		if !ok {
			fmt.Fprintln(stderr, "MCP: unknown server")
			return 1
		}
		var entry map[string]json.RawMessage
		if json.Unmarshal(raw, &entry) != nil || entry == nil {
			fmt.Fprintln(stderr, "MCP: invalid server")
			return 1
		}
		if args[0] == "exposure" {
			entry["exposure"], _ = json.Marshal(args[2])
		} else {
			entry["enabled"], _ = json.Marshal(args[0] == "enable")
		}
		servers[name], _ = json.Marshal(entry)
	default:
		fmt.Fprintln(stderr, "MCP: unknown command")
		return 2
	}
	root["mcpServers"], _ = json.Marshal(servers)
	result, err := json.MarshalIndent(root, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0700)
	}
	if err == nil {
		var f *os.File
		f, err = os.CreateTemp(filepath.Dir(path), ".mcp-*.tmp")
		if err == nil {
			tmp := f.Name()
			defer os.Remove(tmp)
			_, err = f.Write(append(result, '\n'))
			if e := f.Close(); err == nil {
				err = e
			}
			if err == nil {
				err = os.Rename(tmp, path)
			}
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "MCP: cannot save config")
		return 1
	}
	return 0
}
