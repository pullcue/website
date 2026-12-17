# pullcue.dev

The Pull Cue website. The home page is hand-written. The documentation is rendered from the markdown in [pullcue/pullcue](https://github.com/pullcue/pullcue)'s `docs/` folder.

- `index.html`, `styles.css`, `docs.css`, `assets/`: hand-written, copied as they are
- `templates/docs.html`: the shell of every documentation page
- `site.yaml`: what gets copied, and which docs folders are published, in what order
- `build/`: the generator

## Build locally

With pullcue/pullcue checked out next to this repository:

```sh
go run ./build -docs ../pullcue/docs -out site
python3 -m http.server -d site
```

Then open http://localhost:8000. The build warns about docs pages that `site.yaml` doesn't list and about links to missing anchors.

## Deploy

`.github/workflows/pages.yml` builds and deploys to GitHub Pages on every push to `main`, when pullcue/pullcue's docs change, and on demand.

## Copyright

This website is not open source, and is Copyright 2016 Nick Clifford
