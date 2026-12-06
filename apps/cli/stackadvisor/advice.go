// Package stackadvisor provides an offline advisory interface, not a resolver or
// provisioning authority. Candidates must pass the existing factory registry,
// source custody and qualification gates before they can be used to generate.
package stackadvisor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const MaxInput = 64 * 1024

type Option struct {
	ID        string `json:"id"`
	Readiness string `json:"readiness"`
}
type Category struct {
	ID       string   `json:"id"`
	Question string   `json:"question"`
	Multiple bool     `json:"multiple"`
	Options  []Option `json:"options"`
}
type Catalog struct {
	Version    int        `json:"version"`
	Mode       string     `json:"mode"`
	Categories []Category `json:"categories"`
}

func category(id, question, ids string, multiple bool) Category {
	c := Category{ID: id, Question: question, Multiple: multiple}
	for _, s := range strings.Fields(ids) {
		c.Options = append(c.Options, Option{ID: s, Readiness: "unqualified"})
	}
	return c
}

// Options intentionally does not add entries to the generation provider registry.
func Options() Catalog {
	return Catalog{Version: 1, Mode: "advisory-only", Categories: []Category{
		category("backend", "Do you need server-side business logic or only a static site?", "fastify vertigo go ferrakit rust nulang none", false),
		category("database", "What data, transaction, tenant isolation and offline requirements do you have?", "neon supabase self-hosted-postgresql turso-cloud turso-self-hosted sqlite cloudflare-d1 nudb none", false),
		category("auth", "Do you need user accounts, organizations, SSO, passkeys or no login?", "clerk neon-auth supabase-auth nuauth none", false),
		category("email", "Do you need transactional email, marketing email or neither?", "resend aws-ses brevo mailgun smtp none", false),
		category("storage", "Do you need uploads, private objects or S3-compatible storage?", "aws-s3 cloudflare-r2 seaweedfs rustfs custom-s3 none", false),
		category("hosting", "Where must the application run, and do you prefer managed or self-hosted infrastructure?", "vercel google-cloud-run nulang-cloud cloudflare-workers cloudflare-pages fly-io railway render self-hosted local", true),
		category("llm", "Will the product use AI, which models and what budget or routing policy?", "openai anthropic deepseek openrouter nulang-router cloudflare-ai custom-router none", true),
		category("frontend", "Do you need an interactive SPA, server-rendered pages or static content?", "react htmx datastar nulang-web vanilla none", false),
		category("ssg", "If static content is needed, which site generator fits the content workflow?", "hugo astro eleventy zola none", false),
		category("styling", "Which design system and styling approach should the UI use?", "syntyr daisyui tailwind shadcn-ui vanilla-css none", true),
		category("domain", "Will you register a new domain or use one you already own?", "cloudflare namecheap porkbun existing none", false),
		category("dns", "Which service will own DNS records?", "cloudflare route53 existing custom none", false),
		category("cache", "Do you need distributed caching or rate limits beyond the database?", "nulang-fabric upstash-redis self-hosted-valkey none", false),
		category("workflow", "Do you need durable multi-step workflows, retries or long-running jobs?", "nulang-cloud vercel-workflow temporal-cloud temporal-self-hosted restate postgres-jobs none", false),
		category("mobile", "Which mobile or desktop clients must ship?", "react-native expo flutter wails tauri swift kotlin compose capacitor nulang-mobile none", true),
		category("crm", "Do you need an integrated or external sales CRM?", "adacavo hubspot salesforce zoho-crm none", false),
		category("forms", "How should leads, surveys and intake forms be collected?", "tally adacavo-forms native none", false),
		category("analytics", "What analytics and privacy requirements apply?", "websyt plausible umami google-analytics posthog none", true),
		category("search-console", "Which public site indexing and website audit services are needed?", "bing-webmaster google-search-console websyt-dev none", true),
		category("commercial", "Do you need billing, product packaging, distribution and sales measurement?", "dapo-digital-products websyt adacavo stripe none", true),
	}}
}

type Selection struct {
	Version int                 `json:"version" toml:"version"`
	Name    string              `json:"name" toml:"name"`
	Goal    string              `json:"goal,omitempty" toml:"goal"`
	Choices map[string][]string `json:"choices" toml:"choices"`
}
type Question struct {
	Category string `json:"category"`
	Prompt   string `json:"prompt"`
}
type Recommendation struct {
	Category  string   `json:"category"`
	Options   []string `json:"options"`
	Rationale string   `json:"rationale"`
}
type Advice struct {
	Recommendations      []Recommendation `json:"recommendations"`
	Version              int              `json:"version"`
	Mode                 string           `json:"mode"`
	ActivationAuthorized bool             `json:"activation_authorized"`
	Selection            Selection        `json:"selection"`
	Questions            []Question       `json:"questions"`
	Warnings             []string         `json:"warnings"`
	Next                 string           `json:"next"`
}

var namePattern = regexp.MustCompile("^[a-z][a-z0-9-]{0,62}$")

// object rejects duplicate keys, null values and trailing data at both levels
// of the deliberately bounded schema. It does not echo untrusted input.
func object(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errors.New("expected JSON object")
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, errors.New("invalid JSON key")
		}
		k, ok := key.(string)
		if !ok {
			return nil, errors.New("invalid JSON key")
		}
		if _, ok := out[k]; ok {
			return nil, errors.New("duplicate JSON key")
		}
		var v json.RawMessage
		if err = d.Decode(&v); err != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, errors.New("invalid or null JSON value")
		}
		out[k] = v
	}
	if tok, err = d.Token(); err != nil || tok != json.Delim('}') {
		return nil, errors.New("invalid JSON object")
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, errors.New("trailing JSON data")
	}
	return out, nil
}
func decode(r io.Reader, format string) (Selection, error) {
	var s Selection
	raw, err := io.ReadAll(io.LimitReader(r, MaxInput+1))
	if err != nil || len(raw) > MaxInput {
		return s, errors.New("invalid or oversized stack selection")
	}
	switch format {
	case "json":
		obj, err := object(raw)
		if err != nil {
			return s, err
		}
		for k := range obj {
			if k != "version" && k != "name" && k != "choices" && k != "goal" {
				return s, errors.New("unknown JSON stack selection field")
			}
		}
		if obj["version"] == nil || obj["name"] == nil || obj["choices"] == nil {
			return s, errors.New("expected version, name and choices")
		}
		if _, err = object(obj["choices"]); err != nil {
			return s, err
		}
		if err = json.Unmarshal(raw, &s); err != nil {
			return s, errors.New("invalid JSON stack selection")
		}
	case "toml":
		if err = toml.NewDecoder(bytes.NewReader(raw)).DisallowUnknownFields().Decode(&s); err != nil {
			return s, errors.New("invalid or unknown TOML stack selection")
		}
	default:
		return s, errors.New("expected json or toml")
	}
	if s.Version != 1 || !namePattern.MatchString(s.Name) || s.Choices == nil {
		return s, errors.New("invalid stack selection version, name or choices")
	}
	if s.Goal != "" && len(profile(s.Goal)) == 0 {
		return s, errors.New("unknown application goal")
	}
	return s, nil
}

// Advise never performs IO other than reading the supplied document. Missing
// answers remain questions; no guessed credential, provider pin or grant is emitted.
func Advise(r io.Reader, format string) (Advice, error) {
	s, err := decode(r, format)
	if err != nil {
		return Advice{}, err
	}
	a := Advice{Version: 1, Mode: "advisory-only", Selection: s, Questions: []Question{}, Warnings: []string{}, Recommendations: []Recommendation{}, Next: "review choices, verify compatibility and qualify exact provider versions before Dev Plan handoff"}
	catalog := Options()
	cats := map[string]Category{}
	for _, cat := range catalog.Categories {
		cats[cat.ID] = cat
	}
	for id, values := range s.Choices {
		cat, ok := cats[id]
		if !ok {
			return Advice{}, errors.New("unknown stack category")
		}
		if len(values) == 0 || (!cat.Multiple && len(values) != 1) || len(values) > len(cat.Options) {
			return Advice{}, errors.New("invalid selection cardinality")
		}
		allowed := map[string]bool{}
		for _, opt := range cat.Options {
			allowed[opt.ID] = true
		}
		seen := map[string]bool{}
		for _, v := range values {
			if !allowed[v] || seen[v] {
				return Advice{}, errors.New("unknown or duplicate stack option")
			}
			seen[v] = true
		}
		if seen["none"] && len(values) > 1 {
			return Advice{}, errors.New("none cannot be combined with other options")
		}
	}
	if s.Goal == "" {
		a.Questions = append(a.Questions, Question{"goal", "What type of product are you building: vertical-saas, interactive-saas, static-site, digital-product, local-first or edge-app?"})
	}
	for _, cat := range catalog.Categories {
		if _, ok := s.Choices[cat.ID]; !ok {
			a.Questions = append(a.Questions, Question{cat.ID, cat.Question})
		}
	}
	has := func(cat, id string) bool {
		for _, v := range s.Choices[cat] {
			if v == id {
				return true
			}
		}
		return false
	}
	if has("backend", "vertigo") && len(s.Choices["database"]) > 0 && !has("database", "neon") && !has("database", "supabase") && !has("database", "self-hosted-postgresql") {
		a.Warnings = append(a.Warnings, "Vertigo currently requires PostgreSQL; choose a compatible PostgreSQL deployment or a different backend.")
	}
	if has("backend", "none") && len(s.Choices["database"]) > 0 && !has("database", "none") {
		a.Warnings = append(a.Warnings, "A static site must not expose database credentials; qualify an external authenticated API or remove direct database access.")
	}
	if has("backend", "none") && (has("frontend", "htmx") || has("frontend", "datastar")) {
		a.Warnings = append(a.Warnings, "Server-driven frontend interactions require compatible endpoints even when the site has no local backend.")
	}
	if has("database", "sqlite") && (has("hosting", "vercel") || has("hosting", "cloudflare-workers") || has("hosting", "cloudflare-pages") || has("hosting", "google-cloud-run")) {
		a.Warnings = append(a.Warnings, "Qualify durable writable storage and runtime compatibility before using local SQLite with the selected hosting.")
	}
	if has("mobile", "wails") || has("mobile", "tauri") {
		a.Warnings = append(a.Warnings, "Qualify target-specific mobile and desktop support; do not assume parity with native mobile or Expo.")
	}
	if has("llm", "custom-router") {
		a.Warnings = append(a.Warnings, "Custom router endpoints require a separate approved URL and secret-reference policy; no endpoint or credential is accepted here.")
	}
	if has("storage", "seaweedfs") || has("storage", "rustfs") {
		a.Warnings = append(a.Warnings, "Verify exact release license, S3 behavior, security and operational readiness before admitting self-hosted storage.")
	}
	if has("commercial", "dapo-digital-products") {
		a.Warnings = append(a.Warnings, "Commercial primitives require approved private source discovery and independent qualification before reuse.")
	}
	if s.Goal != "" {
		preset := profile(s.Goal)
		conflict := false
		for _, rec := range preset {
			if selected, ok := s.Choices[rec.Category]; ok {
				// A preset is coherent as a group. An explicit different choice
				// suppresses the whole preset; it is never silently replaced.
				if strings.Join(selected, " ") != strings.Join(rec.Options, " ") {
					conflict = true
				}
			}
		}
		if conflict {
			a.Warnings = append(a.Warnings, "Explicit selections differ from the goal preset; review alternatives rather than applying the preset automatically.")
		} else {
			for _, rec := range preset {
				if _, ok := s.Choices[rec.Category]; !ok {
					a.Recommendations = append(a.Recommendations, rec)
				}
			}
		}
	}
	return a, nil
}

// Encode writes JSON only after validation has completed.
func Encode(out io.Writer, in io.Reader, format string) error {
	a, err := Advise(in, format)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(out).Encode(a); err != nil {
		return fmt.Errorf("write advice: %w", err)
	}
	return nil
}

// Profiles are transparent starting points, not measured rankings, and are
// never substituted for the user's selections or admitted registry entries.
func profile(goal string) []Recommendation {
	r := func(cat, opt, why string) Recommendation { return Recommendation{cat, strings.Fields(opt), why} }
	switch goal {
	case "vertical-saas":
		return []Recommendation{r("backend", "vertigo", "Resource-driven CRUD and a small Go operational surface"), r("database", "neon", "Managed PostgreSQL candidate; qualify RLS and required extensions"), r("frontend", "htmx", "Server-rendered CRUD starting point; qualify integration"), r("styling", "syntyr", "Shared design primitives"), r("cache", "none", "Start without a separate cache until measured need")}
	case "interactive-saas":
		return []Recommendation{r("backend", "fastify", "Independent Fastify foundation candidate; no product-repository source copying"), r("database", "neon", "Managed PostgreSQL candidate"), r("frontend", "react", "Rich interactive application candidate"), r("styling", "syntyr", "Shared visual foundations")}
	case "static-site":
		return []Recommendation{r("backend", "none", "No application server required for static content"), r("database", "none", "No persistent application database needed by default"), r("auth", "none", "Public content by default"), r("ssg", "astro", "Static content with optional interactive islands"), r("frontend", "vanilla", "Avoid an unnecessary SPA"), r("hosting", "cloudflare-pages", "Static hosting candidate")}
	case "digital-product":
		return []Recommendation{r("commercial", "dapo-digital-products", "Candidate lifecycle for discovery, packaging, QA and distribution"), r("backend", "fastify", "Independent Fastify foundation candidate; no product-repository source copying"), r("database", "neon", "Managed PostgreSQL candidate"), r("frontend", "react", "Interactive creator experience")}
	case "local-first":
		return []Recommendation{r("backend", "go", "Portable local service candidate"), r("database", "sqlite", "Embedded local database candidate"), r("hosting", "local", "Local deployment by default"), r("cache", "none", "Avoid separate caching infrastructure")}
	case "edge-app":
		return []Recommendation{r("database", "cloudflare-d1", "Edge-oriented managed database candidate"), r("hosting", "cloudflare-workers", "Edge execution candidate; qualify runtime and adapter")}
	default:
		return nil
	}
}
