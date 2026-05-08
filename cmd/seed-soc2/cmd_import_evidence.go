package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const queryCreateMeasure = `
mutation($input: CreateMeasureInput!) {
  createMeasure(input: $input) {
    measureEdge { node { id name } }
  }
}`

const queryLinkControlMeasure = `
mutation($input: CreateControlMeasureMappingInput!) {
  createControlMeasureMapping(input: $input) {
    measureEdge { node { id } }
  }
}`

const queryUploadEvidence = `
mutation($input: UploadMeasureEvidenceInput!) {
  uploadMeasureEvidence(input: $input) {
    evidenceEdge { node { id type state } }
  }
}`

// EvidenceManifest is the JSON shape produced by the inventory agent.
type EvidenceManifest struct {
	GeneratedAt string             `json:"generated_at"`
	SourceRoot  string             `json:"source_root"`
	Evidence    []EvidenceEntry    `json:"evidence"`
}

type EvidenceEntry struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	FilePath       string   `json:"file_path"`
	RelativePath   string   `json:"relative_path"`
	MimeType       string   `json:"mime_type"`
	SizeBytes      int64    `json:"size_bytes"`
	SOC2Controls   []string `json:"soc2_controls"`
	Status         string   `json:"status"`
	DriveURL       *string  `json:"drive_url,omitempty"`
	Category       string   `json:"category"`
	Notes          string   `json:"notes"`
	CompositeCount *int     `json:"composite_count,omitempty"`
}

func (e EvidenceEntry) isComposite() bool {
	return e.MimeType == "application/x-composite" || (e.CompositeCount != nil && *e.CompositeCount > 0)
}

func cmdImportEvidence(ctx context.Context, args []string) error {
	fs := flagSet("import-evidence")
	statePath := fs.String("state", defaultStatePath(), "state file path")
	manifestPath := fs.String("manifest", "contrib/dkt-docker-vm/soc2/evidence-manifest.json", "evidence manifest JSON")
	limit := fs.Int("limit", 0, "stop after N entries (0 = unlimited)")
	maxFilesPerComposite := fs.Int("max-per-composite", 50, "for composite directories, cap files per entry")
	dryRun := fs.Bool("dry-run", false, "print actions without calling the API")
	skipMissing := fs.Bool("skip-missing", true, "skip entries whose file_path doesn't exist")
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
	if len(st.ControlIDsBySection) == 0 {
		return fmt.Errorf("state has no controls; run import-framework first")
	}

	manifestBytes, err := os.ReadFile(*manifestPath)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	var manifest EvidenceManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return fmt.Errorf("parse manifest: %w", err)
	}

	c, err := newClient(st.BaseURL)
	if err != nil {
		return err
	}
	c = c.withToken(st.APIKeyToken)

	processed := 0
	uploaded := 0
	skipped := 0
	for _, e := range manifest.Evidence {
		if *limit > 0 && processed >= *limit {
			break
		}
		processed++

		// Resolve which controls this evidence maps to.
		controlIDs := []string{}
		missingSections := []string{}
		for _, sec := range e.SOC2Controls {
			if id, ok := st.ControlIDsBySection[sec]; ok {
				controlIDs = append(controlIDs, id)
			} else {
				missingSections = append(missingSections, sec)
			}
		}
		if len(controlIDs) == 0 {
			fmt.Printf("[%s] SKIP — no matching controls (manifest says %v)\n", e.ID, e.SOC2Controls)
			skipped++
			continue
		}
		if len(missingSections) > 0 {
			fmt.Printf("[%s] note: missing sections %v (will still import to %v)\n", e.ID, missingSections, e.SOC2Controls)
		}

		// Skip entries with no extant file.
		if !e.isComposite() {
			if _, err := os.Stat(e.FilePath); err != nil {
				if *skipMissing {
					fmt.Printf("[%s] SKIP — file not found: %s\n", e.ID, e.FilePath)
					skipped++
					continue
				}
				return fmt.Errorf("[%s] file missing: %s", e.ID, e.FilePath)
			}
		}

		// Build the measure description.
		desc := buildMeasureDescription(e)

		measureID, ok := st.MeasureIDsByEvidence[e.ID]
		if !ok {
			if *dryRun {
				fmt.Printf("[%s] DRY — would create measure (controls=%v)\n", e.ID, e.SOC2Controls)
				continue
			}
			id, err := createMeasureForEvidence(ctx, c, st.OrganizationID, e, desc)
			if err != nil {
				return fmt.Errorf("[%s] create measure: %w", e.ID, err)
			}
			measureID = id
			st.MeasureIDsByEvidence[e.ID] = id
			// Persist after each measure so a crash mid-loop doesn't lose progress.
			if err := saveState(*statePath, st); err != nil {
				return err
			}

			// Link the measure to each target control.
			for _, ctrlID := range controlIDs {
				if err := linkMeasureToControl(ctx, c, ctrlID, measureID); err != nil {
					return fmt.Errorf("[%s] link control %s: %w", e.ID, ctrlID, err)
				}
			}
			fmt.Printf("[%s] measure %s linked to %d control(s)\n", e.ID, measureID, len(controlIDs))
		} else {
			fmt.Printf("[%s] reusing measure %s\n", e.ID, measureID)
		}

		// Upload the file(s). Skip extensions that the server's file
		// validator does not accept rather than abort the whole batch.
		files, err := resolveFiles(e, *maxFilesPerComposite)
		if err != nil {
			return fmt.Errorf("[%s] resolve files: %w", e.ID, err)
		}
		for _, fp := range files {
			if mimeFor(fp) == "" {
				fmt.Printf("[%s] SKIP unsupported ext: %s\n", e.ID, filepath.Base(fp))
				continue
			}
			if *dryRun {
				fmt.Printf("[%s] DRY — would upload %s\n", e.ID, fp)
				continue
			}
			if err := uploadEvidenceFile(ctx, c, measureID, fp); err != nil {
				fmt.Printf("[%s] WARN upload %s: %v\n", e.ID, filepath.Base(fp), err)
				continue
			}
			uploaded++
			fmt.Printf("[%s] uploaded %s\n", e.ID, filepath.Base(fp))
		}
	}

	fmt.Printf("\nDone. processed=%d uploaded=%d skipped=%d\n", processed, uploaded, skipped)
	return nil
}

// buildMeasureDescription packs the manifest metadata into a single string,
// since Evidence.url isn't writeable through the public API. Auditors and
// future migrations can read this back via the GraphQL `measure { description }`.
func buildMeasureDescription(e EvidenceEntry) string {
	var b strings.Builder
	if e.Notes != "" {
		b.WriteString(e.Notes)
		b.WriteString("\n\n")
	}
	fmt.Fprintf(&b, "Status: %s\n", e.Status)
	fmt.Fprintf(&b, "Category: %s\n", e.Category)
	if e.SizeBytes > 0 {
		fmt.Fprintf(&b, "Source size: %d bytes\n", e.SizeBytes)
	}
	if e.DriveURL != nil && *e.DriveURL != "" {
		fmt.Fprintf(&b, "Drive: %s\n", *e.DriveURL)
	}
	fmt.Fprintf(&b, "Source path: %s\n", e.RelativePath)
	fmt.Fprintf(&b, "Manifest ID: %s\n", e.ID)
	return strings.TrimSpace(b.String())
}

func categoryFromEntry(e EvidenceEntry) string {
	if e.Category != "" {
		return strings.ToUpper(strings.TrimPrefix(strings.SplitN(e.Category, "-", 2)[0], "0"))
	}
	return "EVIDENCE"
}

func createMeasureForEvidence(ctx context.Context, c *client, orgID string, e EvidenceEntry, desc string) (string, error) {
	var resp struct {
		CreateMeasure struct {
			MeasureEdge struct {
				Node struct{ ID, Name string }
			}
		}
	}
	err := c.consoleGQL(ctx, queryCreateMeasure, map[string]any{
		"input": map[string]any{
			"organizationId": orgID,
			"name":           e.Title,
			"description":    desc,
			"category":       e.Category,
		},
	}, &resp)
	if err != nil {
		return "", err
	}
	return resp.CreateMeasure.MeasureEdge.Node.ID, nil
}

func linkMeasureToControl(ctx context.Context, c *client, controlID, measureID string) error {
	var resp struct {
		CreateControlMeasureMapping struct {
			MeasureEdge struct {
				Node struct{ ID string }
			}
		}
	}
	return c.consoleGQL(ctx, queryLinkControlMeasure, map[string]any{
		"input": map[string]any{"controlId": controlID, "measureId": measureID},
	}, &resp)
}

func uploadEvidenceFile(ctx context.Context, c *client, measureID, filePath string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	contentType := mimeFor(filePath)
	if contentType == "" {
		return fmt.Errorf("unsupported file extension: %s", filepath.Ext(filePath))
	}
	vars := map[string]any{
		"input": map[string]any{
			"measureId": measureID,
			"file":      nil,
		},
	}
	var resp struct {
		UploadMeasureEvidence struct {
			EvidenceEdge struct {
				Node struct{ ID, Type, State string }
			}
		}
	}
	return c.uploadFile(ctx, "/api/console/v1/graphql", queryUploadEvidence, vars,
		"variables.input.file", filepath.Base(filePath), contentType, f, true, &resp)
}

// resolveFiles returns the list of on-disk files to upload for one manifest
// entry. For composite directories, walks the directory; for regular entries,
// returns just the single file. Missing composite directories return an empty
// slice rather than an error so the seeder can keep going.
func resolveFiles(e EvidenceEntry, maxPerComposite int) ([]string, error) {
	if !e.isComposite() {
		return []string{e.FilePath}, nil
	}
	if _, err := os.Stat(e.FilePath); err != nil {
		return nil, nil
	}
	var files []string
	err := filepath.Walk(e.FilePath, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		base := filepath.Base(p)
		if base == ".DS_Store" || strings.HasPrefix(base, ".") {
			return nil
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	if maxPerComposite > 0 && len(files) > maxPerComposite {
		files = files[:maxPerComposite]
	}
	return files, nil
}
