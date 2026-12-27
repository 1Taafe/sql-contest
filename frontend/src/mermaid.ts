// The app only renders ER diagrams, so load Mermaid's slim core with just the ER plugin
// instead of pulling every diagram type into the build and the browser.
let loading: ReturnType<typeof create> | null = null

async function create() {
  const [{ default: mermaid }, { er }] = await Promise.all([
    import('mermaid/slim'),
    import('@mermaid-js/diagram-er'),
  ])
  await mermaid.registerPlugins([er])
  return mermaid
}

/** Loads Mermaid and registers the ER diagram plugin once; shared by all diagram views. */
export function loadMermaid() {
  if (!loading) {
    loading = create().catch((error) => {
      loading = null
      throw error
    })
  }
  return loading
}
