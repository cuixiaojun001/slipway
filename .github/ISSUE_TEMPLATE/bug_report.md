---
name: Bug report
about: Something does not work as expected
labels: bug
---

<!-- Thanks for taking the time to report this. Please fill in what you can; remove tokens, passwords and private URLs before posting. -->

### Slipway version

Output of `slipway version` (and the server image tag or commit, if you know it):

### Where it runs

- Server: <!-- e.g. Ubuntu 24.04 installed with install/install.sh, or macOS with hack/dev/up.sh (k3d) -->
- Your computer: <!-- e.g. macOS 15, Windows 11, Ubuntu 24.04 -->

### The app

Framework detected or used: <!-- e.g. Next.js, Vite, FastAPI, static site, Go, or "the project has its own Dockerfile" -->
Does it also happen with one of the projects in `examples/`? <!-- yes / no / did not try -->

### Steps to reproduce

1.
2.
3.

### What you expected

### What happened instead

```
Paste the output of `slipway status` and `slipway logs <deployment-id>` here (or the server log: kubectl -n slipway logs deploy/slipway-server)
```

### Anything else

<!-- Screenshots, the project's package.json / requirements.txt, anything that might help -->
