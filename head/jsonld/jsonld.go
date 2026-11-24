// Package jsonld holds common schema.org types for the JSON-LD structured
// data that search engines read, such as a product's price and stock, to
// show rich results. Add them to a page's head.Head in its Schemas:
//
//	head.Merge(r, head.Head{Schemas: []head.Schema{
//		jsonld.Product{
//			Name:   "Running shoes",
//			Offers: &jsonld.Offer{Price: "49.99", Currency: "USD", Availability: jsonld.InStock},
//		},
//	}})
//
// A field left at its zero value is left out. For another type, use a
// [Thing], or give a struct of your own a SchemaType method.
package jsonld

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"
)

// Thing is a value of any schema.org type, by property, with its type
// under @type, as in a recipe:
//
//	jsonld.Thing{"@type": "Recipe", "name": "Pancakes", "recipeYield": 4}
type Thing map[string]any

// SchemaType returns the thing's @type.
func (t Thing) SchemaType() string {
	kind, _ := t["@type"].(string)

	return kind
}

// Article is a news or blog article, an Article.
type Article struct {
	Headline      string        `json:"headline,omitzero"`
	Description   string        `json:"description,omitzero"`
	Image         string        `json:"image,omitzero"`
	URL           string        `json:"url,omitzero"`
	Author        *Person       `json:"author,omitzero"`
	Publisher     *Organization `json:"publisher,omitzero"`
	DatePublished time.Time     `json:"datePublished,omitzero"`
	DateModified  time.Time     `json:"dateModified,omitzero"`
}

// SchemaType returns Article.
func (Article) SchemaType() string { return "Article" }

// MarshalJSON encodes the article with its @type.
func (a Article) MarshalJSON() ([]byte, error) {
	type plain Article
	return typed(a.SchemaType(), plain(a))
}

// BlogPosting is a blog post, a BlogPosting.
type BlogPosting Article

// SchemaType returns BlogPosting.
func (BlogPosting) SchemaType() string { return "BlogPosting" }

// MarshalJSON encodes the post with its @type.
func (p BlogPosting) MarshalJSON() ([]byte, error) {
	type plain BlogPosting
	return typed(p.SchemaType(), plain(p))
}

// Product is a product for sale, a Product.
type Product struct {
	Name        string `json:"name,omitzero"`
	Description string `json:"description,omitzero"`
	Image       string `json:"image,omitzero"`
	SKU         string `json:"sku,omitzero"`
	Brand       *Brand `json:"brand,omitzero"`
	Offers      *Offer `json:"offers,omitzero"`
}

// SchemaType returns Product.
func (Product) SchemaType() string { return "Product" }

// MarshalJSON encodes the product with its @type.
func (p Product) MarshalJSON() ([]byte, error) {
	type plain Product
	return typed(p.SchemaType(), plain(p))
}

// Offer is an offer to sell a product, an Offer.
type Offer struct {
	// Price is the price as a decimal number, such as 19.99.
	Price string `json:"price,omitzero"`
	// Currency is the price's ISO 4217 currency code, such as USD.
	Currency     string       `json:"priceCurrency,omitzero"`
	Availability Availability `json:"availability,omitzero"`
	URL          string       `json:"url,omitzero"`
}

// SchemaType returns Offer.
func (Offer) SchemaType() string { return "Offer" }

// MarshalJSON encodes the offer with its @type.
func (o Offer) MarshalJSON() ([]byte, error) {
	type plain Offer
	return typed(o.SchemaType(), plain(o))
}

// Availability is whether an offer's product is available, as its
// schema.org URL.
type Availability string

// The availabilities of an offer.
const (
	InStock             Availability = "https://schema.org/InStock"
	OutOfStock          Availability = "https://schema.org/OutOfStock"
	PreOrder            Availability = "https://schema.org/PreOrder"
	BackOrder           Availability = "https://schema.org/BackOrder"
	Discontinued        Availability = "https://schema.org/Discontinued"
	LimitedAvailability Availability = "https://schema.org/LimitedAvailability"
	OnlineOnly          Availability = "https://schema.org/OnlineOnly"
	SoldOut             Availability = "https://schema.org/SoldOut"
)

// Brand is a product's brand, a Brand.
type Brand struct {
	Name string `json:"name,omitzero"`
	Logo string `json:"logo,omitzero"`
}

// SchemaType returns Brand.
func (Brand) SchemaType() string { return "Brand" }

// MarshalJSON encodes the brand with its @type.
func (b Brand) MarshalJSON() ([]byte, error) {
	type plain Brand
	return typed(b.SchemaType(), plain(b))
}

// Organization is a company or another organization, an Organization.
type Organization struct {
	Name string `json:"name,omitzero"`
	URL  string `json:"url,omitzero"`
	Logo string `json:"logo,omitzero"`
	// SameAs are the organization's profiles elsewhere, such as on social
	// networks.
	SameAs []string `json:"sameAs,omitzero"`
}

// SchemaType returns Organization.
func (Organization) SchemaType() string { return "Organization" }

// MarshalJSON encodes the organization with its @type.
func (o Organization) MarshalJSON() ([]byte, error) {
	type plain Organization
	return typed(o.SchemaType(), plain(o))
}

// Person is a person, a Person.
type Person struct {
	Name  string `json:"name,omitzero"`
	URL   string `json:"url,omitzero"`
	Image string `json:"image,omitzero"`
	// SameAs are the person's profiles elsewhere, such as on social
	// networks.
	SameAs []string `json:"sameAs,omitzero"`
}

// SchemaType returns Person.
func (Person) SchemaType() string { return "Person" }

// MarshalJSON encodes the person with their @type.
func (p Person) MarshalJSON() ([]byte, error) {
	type plain Person
	return typed(p.SchemaType(), plain(p))
}

// WebPage is a web page, a WebPage.
type WebPage struct {
	Name        string `json:"name,omitzero"`
	Description string `json:"description,omitzero"`
	URL         string `json:"url,omitzero"`
}

// SchemaType returns WebPage.
func (WebPage) SchemaType() string { return "WebPage" }

// MarshalJSON encodes the page with its @type.
func (p WebPage) MarshalJSON() ([]byte, error) {
	type plain WebPage
	return typed(p.SchemaType(), plain(p))
}

// WebSite is a website, a WebSite.
type WebSite struct {
	Name string `json:"name,omitzero"`
	URL  string `json:"url,omitzero"`
}

// SchemaType returns WebSite.
func (WebSite) SchemaType() string { return "WebSite" }

// MarshalJSON encodes the site with its @type.
func (s WebSite) MarshalJSON() ([]byte, error) {
	type plain WebSite
	return typed(s.SchemaType(), plain(s))
}

// Breadcrumbs are the trail of pages that lead to the page, from the
// home page down, a BreadcrumbList:
//
//	jsonld.Breadcrumbs{{Name: "Home", URL: "https://example.com"}, {Name: "Shop", URL: "https://example.com/shop"}}
type Breadcrumbs []Breadcrumb

// A Breadcrumb is one page in [Breadcrumbs].
type Breadcrumb struct {
	Name string
	URL  string
}

// SchemaType returns BreadcrumbList.
func (Breadcrumbs) SchemaType() string { return "BreadcrumbList" }

// MarshalJSON encodes the trail with its @type, numbering its pages from 1.
func (b Breadcrumbs) MarshalJSON() ([]byte, error) {
	type item struct {
		Type     string `json:"@type"`
		Position int    `json:"position"`
		Name     string `json:"name"`
		Item     string `json:"item"`
	}
	items := make([]item, len(b))
	for i, crumb := range b {
		items[i] = item{"ListItem", i + 1, crumb.Name, crumb.URL}
	}

	return json.Marshal(struct {
		Type  string `json:"@type"`
		Items []item `json:"itemListElement"`
	}{b.SchemaType(), items})
}

// FAQ is a page's frequently asked questions and their answers, an
// FAQPage:
//
//	jsonld.FAQ{{Question: "Is it free?", Answer: "Yes, it is open source."}}
type FAQ []Question

// A Question is one question in an [FAQ], with its answer.
type Question struct {
	Question string
	Answer   string
}

// SchemaType returns FAQPage.
func (FAQ) SchemaType() string { return "FAQPage" }

// MarshalJSON encodes the questions with their @type.
func (f FAQ) MarshalJSON() ([]byte, error) {
	type answer struct {
		Type string `json:"@type"`
		Text string `json:"text"`
	}
	type question struct {
		Type   string `json:"@type"`
		Name   string `json:"name"`
		Answer answer `json:"acceptedAnswer"`
	}
	questions := make([]question, len(f))
	for i, q := range f {
		questions[i] = question{"Question", q.Question, answer{"Answer", q.Answer}}
	}

	return json.Marshal(struct {
		Type     string     `json:"@type"`
		Entities []question `json:"mainEntity"`
	}{f.SchemaType(), questions})
}

// typed encodes value's properties with its @type, so a value nested in
// another keeps its type.
func typed(kind string, value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var properties map[string]jsontext.Value
	if err := json.Unmarshal(encoded, &properties); err != nil {
		return nil, err
	}
	properties["@type"], _ = json.Marshal(kind)

	return json.Marshal(properties, json.Deterministic(true))
}
