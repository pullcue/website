// Command build generates the website: it copies the hand-written files and
// renders the documentation sections from pullcue/pullcue's markdown.
//
// The logos and icons are pullcue/pullcue's too: its assets/ folder is
// copied to /assets/, next to the few files only the site has.
//
//	go run ./build -docs ../pullcue/docs -assets ../pullcue/assets -out site
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"
)

type config struct {
	Static    []string  `yaml:"static"`
	Flatten   []string  `yaml:"flatten_assets"`
	SourceURL string    `yaml:"source_url"`
	Sections  []section `yaml:"sections"`
}

// section is a docs folder that the site publishes. site.yaml gives Source
// and Path; Title and Groups come from pullcue/pullcue's docs/nav.json.
type section struct {
	Source string `yaml:"source"`
	Path   string `yaml:"path"`
	Title  string
	Groups []group
}

// navSection is one folder's entry in docs/nav.json.
type navSection struct {
	Title  string  `json:"title"`
	Groups []group `json:"groups"`
}

type group struct {
	Title string   `json:"title"`
	Pages []string `json:"pages"`
}

// page is one markdown file and what is rendered from it.
type page struct {
	section *section
	name    string // file name without .md
	key     string // source path relative to the docs root, such as installation/index.md
	title   string
	doc     ast.Node
	src     []byte
	ids     map[string]bool
	html    template.HTML
}

func (p *page) url() string {
	if p.name == "index" {
		return "/" + p.section.Path + "/"
	}
	return "/" + p.section.Path + "/" + p.name + "/"
}

func (p *page) outFile(out string) string {
	return filepath.Join(out, filepath.FromSlash(strings.TrimPrefix(p.url(), "/")), "index.html")
}

// Template data.
type navItem struct {
	Title   string
	URL     string
	Current bool
}

type navGroup struct {
	Title string
	Items []navItem
}

type pageData struct {
	Title       string
	Section     string
	SectionPath string
	Nav         []navGroup
	Content     template.HTML
	Prev        *navItem
	Next        *navItem
	EditURL     string
}

var warnings int

func warn(format string, args ...any) {
	warnings++
	log.Printf("warning: "+format, args...)
}

func main() {
	root := flag.String("root", ".", "the website repository")
	docs := flag.String("docs", "../pullcue/docs", "pullcue/pullcue's docs folder")
	assets := flag.String("assets", "../pullcue/assets", "pullcue/pullcue's assets folder, with the logos and icons")
	out := flag.String("out", "site", "where to write the site")
	strict := flag.Bool("strict", false, "fail if there are warnings")
	flag.Parse()
	log.SetFlags(0)

	raw, err := os.ReadFile(filepath.Join(*root, "site.yaml"))
	if err != nil {
		log.Fatal(err)
	}
	var cfg config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		log.Fatalf("site.yaml: %v", err)
	}
	if err := readNav(*docs, cfg.Sections); err != nil {
		log.Fatal(err)
	}
	tmpl, err := template.ParseFiles(filepath.Join(*root, "templates", "docs.html"))
	if err != nil {
		log.Fatal(err)
	}

	if err := os.RemoveAll(*out); err != nil {
		log.Fatal(err)
	}
	for _, s := range cfg.Static {
		if err := copyPath(filepath.Join(*root, s), filepath.Join(*out, s)); err != nil {
			log.Fatal(err)
		}
	}
	// pullcue/pullcue is the one source of the logos and icons, so a file
	// there must not also be in this repository's assets/.
	if err := copyShared(*assets, filepath.Join(*out, "assets"), cfg.Flatten); err != nil {
		log.Fatal(err)
	}

	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithXHTML()),
	)

	// Read and parse every page first, so links can be checked against all of them.
	pages := map[string]*page{}
	var order []*page
	for i := range cfg.Sections {
		s := &cfg.Sections[i]
		listed := map[string]bool{}
		for _, g := range s.Groups {
			for _, name := range g.Pages {
				listed[name] = true
			}
		}
		// Pages in the folder that nav.json does not list still get built,
		// in a group at the end, so a new doc is never missing from the site.
		files, err := filepath.Glob(filepath.Join(*docs, s.Source, "*.md"))
		if err != nil {
			log.Fatal(err)
		}
		var extra []string
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), ".md")
			if !listed[name] {
				warn("%s/%s.md is not in docs/nav.json; adding it under More", s.Source, name)
				extra = append(extra, name)
			}
		}
		// Everything in the folder that is not markdown, such as images/, is
		// copied next to the pages.
		if err := copyAssets(filepath.Join(*docs, s.Source), filepath.Join(*out, filepath.FromSlash(s.Path))); err != nil {
			log.Fatal(err)
		}
		if len(extra) > 0 {
			s.Groups = append(s.Groups, group{Title: "More", Pages: extra})
		}
		for _, g := range s.Groups {
			for _, name := range g.Pages {
				key := path.Join(s.Source, name+".md")
				src, err := os.ReadFile(filepath.Join(*docs, filepath.FromSlash(key)))
				if err != nil {
					log.Fatalf("docs/nav.json lists %s: %v", key, err)
				}
				ctx := parser.NewContext(parser.WithIDs(newGitHubIDs()))
				doc := md.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
				p := &page{section: s, name: name, key: key, doc: doc, src: src, ids: map[string]bool{}}
				p.title, p.ids = headings(doc, src)
				if p.title == "" {
					p.title = name
				}
				pages[key] = p
				order = append(order, p)
			}
		}
	}

	for _, p := range order {
		dropComments(p.doc)
		rewriteLinks(p, pages, cfg.Sections, cfg.SourceURL)
		var buf bytes.Buffer
		if err := md.Renderer().Render(&buf, p.src, p.doc); err != nil {
			log.Fatalf("%s: %v", p.key, err)
		}
		p.html = template.HTML(buf.String())
	}

	for i, p := range order {
		data := pageData{
			Title:       p.title,
			Section:     p.section.Title,
			SectionPath: p.section.Path,
			Content:     p.html,
			EditURL:     cfg.SourceURL + "/" + p.key,
		}
		for _, g := range p.section.Groups {
			ng := navGroup{Title: g.Title}
			for _, name := range g.Pages {
				q := pages[path.Join(p.section.Source, name+".md")]
				ng.Items = append(ng.Items, navItem{Title: q.title, URL: q.url(), Current: q == p})
			}
			data.Nav = append(data.Nav, ng)
		}
		if i > 0 && order[i-1].section == p.section {
			q := order[i-1]
			data.Prev = &navItem{Title: q.title, URL: q.url()}
		}
		if i+1 < len(order) && order[i+1].section == p.section {
			q := order[i+1]
			data.Next = &navItem{Title: q.title, URL: q.url()}
		}
		f := p.outFile(*out)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			log.Fatal(err)
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			log.Fatalf("%s: %v", p.key, err)
		}
		if err := os.WriteFile(f, buf.Bytes(), 0o644); err != nil {
			log.Fatal(err)
		}
	}

	log.Printf("built %d pages into %s, %d warnings", len(order), *out, warnings)
	if *strict && warnings > 0 {
		os.Exit(1)
	}
}

// readNav fills in each section's title and groups from docs/nav.json in the
// docs folder. A folder that site.yaml publishes must have an entry there.
func readNav(docs string, sections []section) error {
	raw, err := os.ReadFile(filepath.Join(docs, "nav.json"))
	if err != nil {
		return err
	}
	var nav map[string]navSection
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&nav); err != nil {
		return fmt.Errorf("docs/nav.json: %w", err)
	}
	published := map[string]bool{}
	for i := range sections {
		s := &sections[i]
		n, ok := nav[s.Source]
		if !ok {
			return fmt.Errorf("site.yaml publishes %s, but docs/nav.json has no entry for it", s.Source)
		}
		s.Title, s.Groups = n.Title, n.Groups
		published[s.Source] = true
	}
	for folder := range nav {
		if !published[folder] {
			warn("docs/nav.json has %s, which site.yaml does not publish", folder)
		}
	}
	return nil
}

// headings returns the page's title, its first level-one heading, and the
// IDs of all its headings.
func headings(doc ast.Node, src []byte) (string, map[string]bool) {
	title := ""
	ids := map[string]bool{}
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		if id, ok := h.AttributeString("id"); ok {
			ids[string(id.([]byte))] = true
		}
		if h.Level == 1 && title == "" {
			title = plainText(h, src)
		}
		return ast.WalkSkipChildren, nil
	})
	return title, ids
}

func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := c.(type) {
		case *ast.Text:
			b.Write(t.Segment.Value(src))
		case *ast.String:
			b.Write(t.Value)
		case *ast.CodeSpan:
			for l := t.FirstChild(); l != nil; l = l.NextSibling() {
				if s, ok := l.(*ast.Text); ok {
					b.Write(s.Segment.Value(src))
				}
			}
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// rewriteLinks points links to other markdown files at their pages on the
// site, or at GitHub when they are not part of it, and checks anchors.
func rewriteLinks(p *page, pages map[string]*page, sections []section, sourceURL string) {
	ast.Walk(p.doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if img, ok := n.(*ast.Image); ok {
			img.Destination = []byte(assetURL(p, string(img.Destination), sections, sourceURL))
			return ast.WalkContinue, nil
		}
		l, ok := n.(*ast.Link)
		if !ok {
			return ast.WalkContinue, nil
		}
		dest := string(l.Destination)
		u, err := url.Parse(dest)
		if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(u.Path, "/") {
			return ast.WalkContinue, nil
		}
		if u.Path == "" { // #anchor on the same page
			if u.Fragment != "" && !p.ids[u.Fragment] {
				warn("%s: link to missing anchor #%s", p.key, u.Fragment)
			}
			return ast.WalkContinue, nil
		}
		target := path.Clean(path.Join(path.Dir(p.key), u.Path))
		frag := ""
		if u.Fragment != "" {
			frag = "#" + u.Fragment
		}
		if q, ok := pages[target]; ok {
			if u.Fragment != "" && !q.ids[u.Fragment] {
				warn("%s: link to missing anchor %s#%s", p.key, target, u.Fragment)
			}
			l.Destination = []byte(q.url() + frag)
		} else if !strings.HasSuffix(target, ".md") {
			l.Destination = []byte(assetURL(p, dest, sections, sourceURL))
		} else {
			if strings.HasPrefix(target, "../") {
				warn("%s: link %s leaves the docs folder", p.key, dest)
			}
			l.Destination = []byte(sourceURL + "/" + target + frag)
		}
		return ast.WalkContinue, nil
	})
}

// assetURL gives the address of a file, such as an image, that a page links
// to: its copy on the site when it is in a published folder, or GitHub.
func assetURL(p *page, dest string, sections []section, sourceURL string) string {
	u, err := url.Parse(dest)
	if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(u.Path, "/") || u.Path == "" {
		return dest
	}
	target := path.Clean(path.Join(path.Dir(p.key), u.Path))
	for _, s := range sections {
		if rel, ok := strings.CutPrefix(target, s.Source+"/"); ok {
			return "/" + s.Path + "/" + rel
		}
	}
	return sourceURL + "/" + target + "?raw=true"
}

// dropComments removes HTML comments, such as notes for whoever adds the
// screenshots, so that nothing of them reaches the page.
func dropComments(doc ast.Node) {
	var drop []ast.Node
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if b, ok := n.(*ast.HTMLBlock); ok && b.HTMLBlockType == ast.HTMLBlockType2 {
			drop = append(drop, n)
		}
		return ast.WalkContinue, nil
	})
	for _, n := range drop {
		n.Parent().RemoveChild(n.Parent(), n)
	}
}

// copyAssets copies the files in a docs folder that are not markdown.
func copyAssets(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(d.Name(), ".md") || d.Name() == ".DS_Store" {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// gitHubIDs makes heading IDs the way GitHub does, so that anchors written
// for GitHub work on the site too.
type gitHubIDs struct{ seen map[string]int }

func newGitHubIDs() *gitHubIDs { return &gitHubIDs{seen: map[string]int{}} }

var nonSlug = regexp.MustCompile(`[^\p{L}\p{N}\p{M}\s_-]`)

func (g *gitHubIDs) Generate(value []byte, kind ast.NodeKind) []byte {
	s := strings.ToLower(string(value))
	s = nonSlug.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return '-'
		}
		return r
	}, s)
	id := s
	if n := g.seen[s]; n > 0 {
		id = fmt.Sprintf("%s-%d", s, n)
	}
	g.seen[s]++
	return []byte(id)
}

func (g *gitHubIDs) Put(value []byte) { g.seen[string(value)]++ }

// copyShared copies pullcue/pullcue's assets folder, and fails if a file in
// it is already in the output. Files in the flatten folders are copied
// without their folder.
func copyShared(src, dst string, flatten []string) error {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("pullcue/pullcue's assets: %w", err)
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == ".DS_Store" {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if dir, file, ok := strings.Cut(filepath.ToSlash(rel), "/"); ok && slices.Contains(flatten, dir) {
			rel = filepath.FromSlash(file)
		}
		if _, err := os.Stat(filepath.Join(dst, rel)); err == nil {
			return fmt.Errorf("assets/%s comes from two places; keep one copy, in pullcue/pullcue", filepath.ToSlash(rel))
		}
		return copyPath(p, filepath.Join(dst, rel))
	})
}

func copyPath(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if slices.Contains([]string{".DS_Store"}, d.Name()) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}
