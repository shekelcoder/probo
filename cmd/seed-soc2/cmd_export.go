package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// queryExportData pulls every framework + control + measure (with linked
// controls and evidence list) for the configured organization. Evidence files
// are then downloaded one by one via their presigned URL.
const queryExportData = `
query($orgId: ID!) {
  node(id: $orgId) {
    ... on Organization {
      id
      name
      frameworks(first: 100) {
        edges {
          node {
            id name description
            controls(first: 500) {
              edges { node { id sectionTitle name description } }
            }
          }
        }
      }
      measures(first: 500) {
        edges {
          node {
            id name description category state
            controls(first: 50) { edges { node { id sectionTitle } } }
            evidences(first: 200) {
              edges {
                node {
                  id type state url
                  description
                  file {
                    id fileName mimeType size downloadUrl
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`

func cmdExport(ctx context.Context, args []string) error {
	fs := flagSet("export")
	statePath := fs.String("state", defaultStatePath(), "state file path")
	outDir := fs.String("out-dir", "contrib/dkt-docker-vm/soc2/exports", "output directory for tarball")
	skipBinaries := fs.Bool("skip-binaries", false, "only export JSON metadata, no evidence files")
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

	var exp exportData
	if err := c.consoleGQL(ctx, queryExportData, map[string]any{"orgId": st.OrganizationID}, &exp); err != nil {
		return fmt.Errorf("fetch export data: %w", err)
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}
	ts := time.Now().UTC().Format("20060102T150405Z")
	tarPath := filepath.Join(*outDir, fmt.Sprintf("probo-soc2-%s.tgz", ts))
	out, err := os.Create(tarPath)
	if err != nil {
		return err
	}
	defer out.Close()

	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)

	// Manifest first.
	manifestBytes, err := json.MarshalIndent(exp.Node, "", "  ")
	if err != nil {
		return err
	}
	if err := writeTarFile(tw, "manifest.json", manifestBytes); err != nil {
		return err
	}

	count := 0
	if !*skipBinaries {
		for _, mEdge := range exp.Node.Measures.Edges {
			m := mEdge.Node
			for _, eEdge := range m.Evidences.Edges {
				ev := eEdge.Node
				if ev.Type != "FILE" || ev.File == nil || ev.File.DownloadURL == "" {
					continue
				}
				name := sanitizeFilename(ev.File.FileName)
				if name == "" {
					name = ev.ID
				}
				path := fmt.Sprintf("evidence/%s/%s/%s", sanitizeFilename(m.Name), ev.ID, name)
				bw, err := downloadToBytes(ctx, c, ev.File.DownloadURL)
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: cannot fetch %s: %v\n", ev.ID, err)
					continue
				}
				if err := writeTarFile(tw, path, bw); err != nil {
					return err
				}
				count++
			}
		}
	}

	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	fi, _ := os.Stat(tarPath)
	fmt.Printf("wrote %s (%d files, %.1f MB)\n", tarPath, count, float64(fi.Size())/1024/1024)
	return nil
}

type exportData struct {
	Node struct {
		ID, Name   string
		Frameworks struct {
			Edges []struct {
				Node struct {
					ID, Name, Description string
					Controls              struct {
						Edges []struct {
							Node struct {
								ID, SectionTitle, Name, Description string
							}
						}
					}
				}
			}
		}
		Measures struct {
			Edges []struct {
				Node struct {
					ID, Name, Description, Category, State string
					Controls                               struct {
						Edges []struct {
							Node struct{ ID, SectionTitle string }
						}
					}
					Evidences struct {
						Edges []struct {
							Node struct {
								ID, Type, State, URL, Description string
								File                              *struct {
									ID, FileName, MimeType, DownloadURL string
									Size                                int64
								}
							}
						}
					}
				}
			}
		}
	}
}

func writeTarFile(tw *tar.Writer, name string, data []byte) error {
	hdr := &tar.Header{
		Name:    name,
		Mode:    0o644,
		Size:    int64(len(data)),
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func downloadToBytes(ctx context.Context, c *client, rawURL string) ([]byte, error) {
	if _, err := url.Parse(rawURL); err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	var buf strings.Builder
	_, err := c.downloadURL(ctx, rawURL, stringBuilderWriter{&buf})
	if err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

type stringBuilderWriter struct{ b *strings.Builder }

func (w stringBuilderWriter) Write(p []byte) (int, error) { return w.b.Write(p) }

var _ io.Writer = stringBuilderWriter{}

func sanitizeFilename(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	if s == "" || s == "." || s == ".." {
		return "_"
	}
	return s
}
