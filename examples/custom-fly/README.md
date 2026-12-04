# Custom recipe: Fly.io

Pilum has no built-in recipe for Fly.io. This project adds one, in [`recipes/fly.yaml`](recipes/fly.yaml), and deploys a static site with it.

```
custom-fly/
├── .pilum.yml          # recipes: [./recipes]
├── recipes/fly.yaml    # the project recipe
└── web/
    ├── pilum.yaml      # provider: fly
    ├── Dockerfile
    ├── fly.toml        # Fly app config: the port nginx listens on
    └── index.html
```

The recipe reuses two of Pilum's own steps, `build docker image` and `publish to registry`, by naming them and leaving out `command:`. Only the deploy is Fly-specific:

```yaml
- name: deploy to fly
  command: ["flyctl", "deploy", "--app", "${fly.app}", "--config", "${service.path}/fly.toml", "--image", "${image}", "--strategy", "${fly.strategy}"]
```

`${fly.app}` comes from `fly.app` in `web/pilum.yaml`, and `${service.path}` is `web`, the folder holding it, so Fly reads `web/fly.toml`. `${fly.strategy}` isn't set there, so it takes the recipe's default, `rolling`. `${image}` is the image Pilum built and pushed.

## Try it

```bash
cd examples/custom-fly
pilum recipes            # lists fly, marked (recipes/fly.yaml)
pilum check              # validates web against the fly recipe
pilum dry-run -t v1      # prints the three commands
```

```
→ docker build --platform linux/amd64 -t registry.fly.io/acme-web:v1 ... -f web/Dockerfile web
→ docker push registry.fly.io/acme-web:v1
→ flyctl deploy --app acme-web --config web/fly.toml --image registry.fly.io/acme-web:v1 --strategy rolling
```

## Deploy it for real

1. Install [flyctl](https://fly.io/docs/flyctl/install/) and sign in: `fly auth login`.
2. Create the app once: `fly apps create <your-app>`. Put its name in `web/pilum.yaml`, as both `fly.app` and `image_name`.
3. Let Docker push to Fly's registry: `fly auth docker`.
4. `pilum deploy -t v1`

A Cloud Run or Lambda service in the same project deploys in the same run: the project recipe loads alongside the built-in ones.
