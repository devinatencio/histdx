# histdx site

Static one-page site. No build step, no framework, no external assets.

## Preview

```sh
python3 -m http.server 8080 --directory site
# http://localhost:8080
```

## Deploy

`.github/workflows/pages.yml` publishes this directory to GitHub Pages on pushes
to `main` that touch `site/`.

Live URL: <https://devinatencio.github.io/histdx/>
