// delivery-draft renders an offline, nonbinding proposal from explicit inputs.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"unicode/utf8"

	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
)

const maxInput = 64 * 1024

// Exact, required object keys prevent ambiguous casing, duplicates, omitted
// numeric fields and null from silently becoming zero in encoding/json.
func object(d *json.Decoder, fields map[string]func() error) error {
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return fmt.Errorf("expected object")
	}
	seen := make(map[string]bool, len(fields))
	for d.More() {
		token, err = d.Token()
		key, ok := token.(string)
		f, known := fields[key]
		if err != nil || !ok || !known || seen[key] {
			return fmt.Errorf("unknown or duplicate field")
		}
		seen[key] = true
		if err = f(); err != nil {
			return err
		}
	}
	token, err = d.Token()
	if err != nil || token != json.Delim('}') || len(seen) != len(fields) {
		return fmt.Errorf("incomplete object")
	}
	return nil
}

func array(d *json.Decoder, element func() error) error {
	token, err := d.Token()
	if err != nil || token != json.Delim('[') {
		return fmt.Errorf("expected array")
	}
	for i := 0; d.More(); i++ {
		if i >= 256 {
			return fmt.Errorf("too many entries")
		}
		if err = element(); err != nil {
			return err
		}
	}
	token, err = d.Token()
	if err != nil || token != json.Delim(']') {
		return fmt.Errorf("invalid array")
	}
	return nil
}

func decodeQuote(raw []byte) (factoryspec.DeliveryQuote, error) {
	var q factoryspec.DeliveryQuote
	if !utf8.Valid(raw) {
		return q, fmt.Errorf("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	str := func(p *string) func() error {
		return func() error {
			t, e := d.Token()
			s, ok := t.(string)
			if e != nil || !ok {
				return fmt.Errorf("expected string")
			}
			*p = s
			return nil
		}
	}
	num := func(p *int64) func() error {
		return func() error {
			t, e := d.Token()
			n, ok := t.(json.Number)
			if e != nil || !ok {
				return fmt.Errorf("expected integer")
			}
			v, e := n.Int64()
			if e != nil {
				return fmt.Errorf("invalid integer")
			}
			*p = v
			return nil
		}
	}
	err := object(d, map[string]func() error{
		"offer_id": str(&q.OfferID), "revision": str(&q.Revision), "scope_id": str(&q.ScopeID), "tenant_id": str(&q.TenantID),
		"revenue": func() error {
			return object(d, map[string]func() error{"catalog_version": str(&q.Revenue.CatalogVersion), "currency": str(&q.Revenue.Currency), "minor_units": num(&q.Revenue.MinorUnits)})
		},
		"cost_catalog": func() error {
			return object(d, map[string]func() error{
				"version": str(&q.CostCatalog.Version), "currency": str(&q.CostCatalog.Currency),
				"rates": func() error {
					return array(d, func() error {
						var r factoryspec.OperationRate
						if e := object(d, map[string]func() error{"id": str(&r.ID), "minor_units": num(&r.MinorUnits)}); e != nil {
							return e
						}
						q.CostCatalog.Rates = append(q.CostCatalog.Rates, r)
						return nil
					})
				},
			})
		},
		"cost_quantities": func() error {
			return array(d, func() error {
				var r factoryspec.OperationQuantity
				if e := object(d, map[string]func() error{"id": str(&r.ID), "quantity": num(&r.Quantity)}); e != nil {
					return e
				}
				q.CostQuantities = append(q.CostQuantities, r)
				return nil
			})
		},
	})
	if err != nil {
		return q, err
	}
	if _, err = d.Token(); err != io.EOF {
		return q, fmt.Errorf("unexpected trailing input")
	}
	return q, nil
}

const proposalHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Proposal candidate</title></head>
<body><main><h1>Proposal candidate — REVIEW ONLY</h1>
<p>Nonbinding draft. Not an invoice, order, approved offer or acceptance record.</p>
<h2>Offer: {{.OfferID}}</h2><p>Revision: {{.Revision}}</p>
<p>Proposed revenue: {{.Revenue.MinorUnits}} minor units ({{.Revenue.Currency}}). Currency exponent, period and approved scope must be confirmed.</p>
<h2>Proposed acceptance requirements</h2><ul>{{range .AcceptanceCriteria}}<li>{{.}}</li>{{end}}</ul>
<p>Deliverables, exclusions, support, payment terms and authorization require independent approval before use.</p>
</main></body></html>
`

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 || (args[0] != "json" && args[0] != "html") {
		return fmt.Errorf("usage: delivery-draft json|html")
	}
	raw, err := io.ReadAll(io.LimitReader(in, maxInput+1))
	if err != nil || len(raw) > maxInput {
		return fmt.Errorf("cannot read bounded proposal input")
	}
	q, err := decodeQuote(raw)
	if err != nil {
		return err
	}
	p, err := q.Draft()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if args[0] == "json" {
		err = json.NewEncoder(&buf).Encode(p)
	} else {
		tmpl, e := template.New("proposal").Parse(proposalHTML)
		if e != nil {
			return e
		}
		// Explicit projection excludes tenant, internal scope and cost fields.
		err = tmpl.Execute(&buf, struct {
			OfferID, Revision string
			Revenue           struct {
				MinorUnits int64
				Currency   string
			}
			AcceptanceCriteria []string
		}{OfferID: p.OfferID, Revision: p.Revision, Revenue: struct {
			MinorUnits int64
			Currency   string
		}{p.Revenue.MinorUnits, p.Revenue.Currency}, AcceptanceCriteria: p.AcceptanceCriteria})
	}
	if err != nil {
		return err
	}
	_, err = io.Copy(out, &buf)
	return err
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
