package mcp

import (
	"fmt"
	"strings"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
)

func (s *Shared) Remove(name string) error {
	if s == nil {
		return fmt.Errorf("mcp: not configured")
	}
	path, ok := s.serverFile(name)
	if !ok {
		return fmt.Errorf("mcp: unknown server %q", name)
	}
	if err := s.write(func() error { return config.DeleteMCPServer(path, name) }); err != nil {
		return err
	}
	if mgr := s.manager(); mgr != nil {
		mgr.Remove(name)
	}
	return nil
}

func (s *Shared) Add(spec protocol.MCPAddSpec) error { return s.AddServerFromSpec(spec) }

func (s *Shared) AddServerFromSpec(spec protocol.MCPAddSpec) error {
	if s == nil {
		return fmt.Errorf("mcp: not configured")
	}
	spec.Name = strings.TrimSpace(spec.Name)
	if spec.Name == "" {
		return fmt.Errorf("mcp: server name is required")
	}
	if spec.URL == "" && spec.Command == "" {
		return fmt.Errorf("mcp: server %q needs a url or a command", spec.Name)
	}
	if spec.URL != "" && strings.TrimSpace(spec.Command) != "" {
		return fmt.Errorf("mcp: server %q needs either a url or a command, not both", spec.Name)
	}
	path, err := s.addPath(spec.Scope)
	if err != nil {
		return err
	}
	srv := &config.MCPServer{Name: spec.Name, URL: spec.URL, Command: spec.Command, Args: spec.Args, Env: spec.Env, Headers: spec.Headers, Cwd: spec.Cwd, Description: spec.Description, DeferredAll: spec.DeferredAll, HasDeferred: spec.HasDeferred, DeferredTools: spec.DeferredTools, Enabled: spec.Enabled, Source: path}
	if err := s.write(func() error { return config.UpsertMCPServer(path, srv) }); err != nil {
		return err
	}
	srv.Source = path
	if mgr := s.manager(); mgr != nil {
		mgr.Add(*srv)
	} else {
		s.Reload()
	}
	return nil
}

func (s *Shared) addPath(scope string) (string, error) {
	paths, err := config.DefaultMCPPaths(s.cwd)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(strings.TrimSpace(scope), "global") {
		for i := len(paths) - 1; i >= 0; i-- {
			if !paths[i].Project {
				return paths[i].Path, nil
			}
		}
		if len(paths) > 0 {
			return paths[0].Path, nil
		}
		return "", fmt.Errorf("mcp: no mcp.json path for global scope")
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("mcp: no mcp.json path")
	}
	return paths[len(paths)-1].Path, nil
}
