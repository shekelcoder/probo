package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

const queryImportFramework = `
mutation($input: ImportFrameworkInput!) {
  importFramework(input: $input) {
    frameworkEdge { node { id name } }
  }
}`

const queryFrameworkControls = `
query($id: ID!, $first: Int!, $after: CursorKey) {
  node(id: $id) {
    ... on Framework {
      id
      name
      controls(first: $first, after: $after, orderBy: { direction: ASC, field: SECTION_TITLE }) {
        edges {
          node { id sectionTitle name }
        }
        pageInfo { hasNextPage endCursor }
      }
    }
  }
}`

func cmdImportFramework(ctx context.Context, args []string) error {
	fs := flagSet("import-framework")
	statePath := fs.String("state", defaultStatePath(), "state file path")
	frameworkPath := fs.String("file", "apps/console/public/data/frameworks/SOC2.json", "framework JSON path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := loadState(*statePath)
	if err != nil {
		return err
	}
	if st.OrganizationID == "" || st.APIKeyToken == "" {
		return fmt.Errorf("state has no organization_id / api_key_token; run bootstrap first")
	}

	c, err := newClient(st.BaseURL)
	if err != nil {
		return err
	}
	c = c.withToken(st.APIKeyToken)

	// 1. Import the framework via multipart upload (idempotent — second call
	//    returns a unique-violation error, which we treat as "already imported").
	if st.FrameworkID == "" {
		f, err := os.Open(*frameworkPath)
		if err != nil {
			return fmt.Errorf("open framework file: %w", err)
		}
		defer f.Close()

		vars := map[string]any{
			"input": map[string]any{
				"organizationId": st.OrganizationID,
				"file":           nil,
			},
		}
		var resp struct {
			ImportFramework struct {
				FrameworkEdge struct {
					Node struct{ ID, Name string }
				}
			}
		}
		err = c.uploadFile(ctx, "/api/console/v1/graphql", queryImportFramework, vars,
			"variables.input.file", filepath.Base(*frameworkPath), "application/json", f, true, &resp)
		if err != nil {
			return fmt.Errorf("import framework: %w", err)
		}
		st.FrameworkID = resp.ImportFramework.FrameworkEdge.Node.ID
		st.FrameworkName = resp.ImportFramework.FrameworkEdge.Node.Name
		fmt.Printf("imported framework %s (%s)\n", st.FrameworkName, st.FrameworkID)
	} else {
		fmt.Printf("reusing framework %s (%s)\n", st.FrameworkName, st.FrameworkID)
	}

	// 2. Page through the framework's controls and remember each control's GID
	//    keyed by its SOC 2 section title (e.g. "CC6.1").
	st.ControlIDsBySection = map[string]string{}
	var after *string
	for {
		vars := map[string]any{
			"id":    st.FrameworkID,
			"first": 200,
		}
		if after != nil {
			vars["after"] = *after
		}
		var resp struct {
			Node struct {
				Controls struct {
					Edges []struct {
						Node struct{ ID, SectionTitle, Name string }
					}
					PageInfo struct {
						HasNextPage bool
						EndCursor   *string
					}
				}
			}
		}
		if err := c.consoleGQL(ctx, queryFrameworkControls, vars, &resp); err != nil {
			return fmt.Errorf("list framework controls: %w", err)
		}
		for _, e := range resp.Node.Controls.Edges {
			st.ControlIDsBySection[e.Node.SectionTitle] = e.Node.ID
		}
		if !resp.Node.Controls.PageInfo.HasNextPage || resp.Node.Controls.PageInfo.EndCursor == nil {
			break
		}
		after = resp.Node.Controls.PageInfo.EndCursor
	}
	fmt.Printf("indexed %d controls\n", len(st.ControlIDsBySection))

	return saveState(*statePath, st)
}
