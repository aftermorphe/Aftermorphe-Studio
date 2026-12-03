// Command notion-setup creates the CRM databases in your Notion workspace.
//
//  1. In Notion, create an internal integration (Settings → Connections →
//     Develop or manage integrations) and copy its secret.
//  2. Create a page called "Aftermorphe CRM" and share it with the integration
//     (••• → Connections → add your integration).
//  3. Run:
//     NOTION_TOKEN=secret_xxx go run ./cmd/notion-setup -parent <page URL or ID>
//
// It prints NOTION_LEADS_DB and NOTION_ACTIVITIES_DB for your .env.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/config"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

func main() {
	parent := flag.String("parent", "", "URL or ID of the Notion page to create the databases in")
	flag.Parse()
	token := os.Getenv("NOTION_TOKEN")
	if token == "" || *parent == "" {
		fmt.Fprintln(os.Stderr, "usage: NOTION_TOKEN=secret_xxx go run ./cmd/notion-setup -parent <page URL or ID>")
		os.Exit(2)
	}
	pageID := config.NormalizeID(*parent)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := notion.New(token, "")

	leadsDB, err := c.CreateDatabase(ctx, pageID, "Leads", leads.LeadsSchema())
	if err != nil {
		fail("creating the Leads database", err)
	}
	actDB, err := c.CreateDatabase(ctx, pageID, "Activities", leads.ActivitiesSchema(leadsDB))
	if err != nil {
		fail("creating the Activities database", err)
	}
	fmt.Println("Created both databases. Add these to your .env (or fly secrets):")
	fmt.Printf("NOTION_LEADS_DB=%s\nNOTION_ACTIVITIES_DB=%s\n", config.NormalizeID(leadsDB), config.NormalizeID(actDB))
	fmt.Println("\nIn Notion, open Leads and add a Board view grouped by Stage for the pipeline.")
}

func fail(what string, err error) {
	fmt.Fprintf(os.Stderr, "Failed %s: %v\n", what, err)
	if notion.IsNotFound(err) {
		fmt.Fprintln(os.Stderr, "Is the page shared with your integration? Page ••• → Connections → add it.")
	}
	os.Exit(1)
}
