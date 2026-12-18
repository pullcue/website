# pullcue.dev

The PullCue website. The home page is hand-written. The documentation is rendered from the markdown in [pullcue/pullcue](https://github.com/pullcue/pullcue)'s `docs/` folder.

- `index.html`, `styles.css`, `docs.css`: hand-written, copied as they are
- `/assets/`: the logos, favicons and the icons in PullCue's Slack messages, copied by the build from pullcue/pullcue's `assets/`. Keep them there, not here.
- `templates/docs.html`: the shell of every documentation page
- `site.yaml`: what gets copied, and which docs folders are published, at which paths
- pullcue/pullcue's `docs/nav.json`: each published folder's title, and its pages in sidebar order, in groups. A new docs page needs no change here.
- `build/`: the generator

## Build locally

With pullcue/pullcue checked out next to this repository:

```sh
go run ./build -docs ../pullcue/docs -assets ../pullcue/assets -out site
python3 -m http.server -d site
```

Then open http://localhost:8000. The build warns about docs pages that `docs/nav.json` doesn't list and about links to missing anchors.

## Deploy

`.github/workflows/pages.yml` builds and deploys to GitHub Pages on every push to `main`, when pullcue/pullcue's docs or assets change, and on demand.

## Copyright

This website is not open source, and is Copyright 2016 Nick Clifford

## Licence

This repository is not open source. See [COPYRIGHT](COPYRIGHT). The PullCue software, and the documentation this site renders from pullcue/pullcue, are licensed under AGPL-3.0 in that repository.
