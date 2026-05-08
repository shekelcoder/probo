package main

import (
	"context"
	"fmt"
	"time"
)

const querySignIn = `
mutation($input: SignInInput!) {
  signIn(input: $input) {
    identity { id email }
    session { id }
  }
}`

const queryCreateOrg = `
mutation($input: CreateOrganizationInput!) {
  createOrganization(input: $input) {
    organization { id name }
  }
}`

const queryViewerOrgs = `
query {
  viewer {
    profiles(first: 100) {
      edges {
        node {
          organization { id name }
        }
      }
    }
  }
}`

const queryAssumeOrg = `
mutation($input: AssumeOrganizationSessionInput!) {
  assumeOrganizationSession(input: $input) {
    result {
      __typename
      ... on OrganizationSessionCreated {
        session { id }
      }
    }
  }
}`

const queryCreateAPIKey = `
mutation($input: CreatePersonalAPIKeyInput!) {
  createPersonalAPIKey(input: $input) {
    token
    personalAPIKeyEdge { node { id name } }
  }
}`

func cmdBootstrap(ctx context.Context, args []string) error {
	fs := flagSet("bootstrap")
	baseURL := fs.String("base-url", "https://probo.example.com", "Probo base URL")
	email := fs.String("email", "", "admin email (required)")
	password := fs.String("password", "", "admin password (required)")
	orgName := fs.String("org", "Shekel Mobility — SOC 2", "organization name")
	keyName := fs.String("api-key-name", "seed-soc2", "name of personal API key")
	statePath := fs.String("state", defaultStatePath(), "state file path")
	expiresDays := fs.Int("expires-days", 365, "API key validity in days")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" || *password == "" {
		return fmt.Errorf("--email and --password are required")
	}

	st, err := loadState(*statePath)
	if err != nil {
		return err
	}
	st.BaseURL = *baseURL
	st.AdminEmail = *email

	c, err := newClient(*baseURL)
	if err != nil {
		return err
	}

	// 1. Sign in (root session, no org context yet).
	var signInResp struct {
		SignIn struct {
			Identity *struct {
				ID, Email string
			}
		}
	}
	err = c.connectGQL(ctx, querySignIn, map[string]any{
		"input": map[string]any{
			"email":    *email,
			"password": *password,
		},
	}, &signInResp)
	if err != nil {
		return fmt.Errorf("sign in: %w", err)
	}
	if signInResp.SignIn.Identity == nil {
		return fmt.Errorf("sign in returned no identity")
	}
	fmt.Printf("signed in as %s\n", signInResp.SignIn.Identity.Email)

	// 2. Create or reuse organisation. Probo silently creates a TrustCenter
	//    alongside the org, and createOrganization fails if one exists, so we
	//    look up the viewer's existing memberships first and reuse on match.
	if st.OrganizationID == "" {
		var viewerResp struct {
			Viewer *struct {
				Profiles struct {
					Edges []struct {
						Node struct {
							Organization *struct{ ID, Name string }
						}
					}
				}
			}
		}
		if err := c.connectGQL(ctx, queryViewerOrgs, nil, &viewerResp); err != nil {
			return fmt.Errorf("list viewer orgs: %w", err)
		}
		if viewerResp.Viewer != nil {
			for _, e := range viewerResp.Viewer.Profiles.Edges {
				if e.Node.Organization != nil && e.Node.Organization.Name == *orgName {
					st.OrganizationID = e.Node.Organization.ID
					st.OrganizationName = e.Node.Organization.Name
					fmt.Printf("found existing organisation %s (%s)\n", st.OrganizationName, st.OrganizationID)
					break
				}
			}
		}
	}
	if st.OrganizationID == "" {
		var createOrgResp struct {
			CreateOrganization struct {
				Organization *struct{ ID, Name string }
			}
		}
		err = c.connectGQL(ctx, queryCreateOrg, map[string]any{
			"input": map[string]any{"name": *orgName},
		}, &createOrgResp)
		if err != nil {
			return fmt.Errorf("create organisation: %w", err)
		}
		if createOrgResp.CreateOrganization.Organization == nil {
			return fmt.Errorf("create organisation returned nil")
		}
		st.OrganizationID = createOrgResp.CreateOrganization.Organization.ID
		st.OrganizationName = createOrgResp.CreateOrganization.Organization.Name
		fmt.Printf("created organisation %s (%s)\n", st.OrganizationName, st.OrganizationID)
	} else {
		fmt.Printf("reusing organisation %s (%s)\n", st.OrganizationName, st.OrganizationID)
	}

	// 3. Switch session into the org so console-API calls have the right scope.
	err = c.connectGQL(ctx, queryAssumeOrg, map[string]any{
		"input": map[string]any{
			"organizationId": st.OrganizationID,
			"continue":       *baseURL + "/",
		},
	}, nil)
	if err != nil {
		return fmt.Errorf("assume organization session: %w", err)
	}

	// 4. Mint a personal API key for subsequent runs.
	if st.APIKeyToken == "" {
		expiresAt := time.Now().AddDate(0, 0, *expiresDays).UTC().Format(time.RFC3339)
		var keyResp struct {
			CreatePersonalAPIKey struct {
				Token              string
				PersonalAPIKeyEdge struct {
					Node struct{ ID, Name string }
				}
			}
		}
		err = c.connectGQL(ctx, queryCreateAPIKey, map[string]any{
			"input": map[string]any{
				"name":      *keyName,
				"expiresAt": expiresAt,
			},
		}, &keyResp)
		if err != nil {
			return fmt.Errorf("create API key: %w", err)
		}
		st.APIKeyToken = keyResp.CreatePersonalAPIKey.Token
		st.APIKeyID = keyResp.CreatePersonalAPIKey.PersonalAPIKeyEdge.Node.ID
		fmt.Printf("minted personal API key %s (id=%s, expires %s)\n",
			keyResp.CreatePersonalAPIKey.PersonalAPIKeyEdge.Node.Name, st.APIKeyID, expiresAt)
	} else {
		fmt.Printf("reusing existing API key %s\n", st.APIKeyID)
	}

	if err := saveState(*statePath, st); err != nil {
		return err
	}
	fmt.Printf("state saved to %s\n", *statePath)
	return nil
}
