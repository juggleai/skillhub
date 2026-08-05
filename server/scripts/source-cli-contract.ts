import { pathToFileURL } from 'node:url'

const registry = process.env.SKILLHUB_CONTRACT_REGISTRY
const token = process.env.SKILLHUB_CONTRACT_TOKEN
const clientSource = process.env.SKILLHUB_SOURCE_CLI_CLIENT
const archivePath = process.env.SKILLHUB_CONTRACT_ARCHIVE

if (!registry || !token || !clientSource || !archivePath) {
  throw new Error('CLI contract environment is incomplete')
}

const { SkillHubClient } = await import(pathToFileURL(clientSource).href)
const client = new SkillHubClient(registry, token)
const archive = Bun.file(archivePath)

const user = await client.whoami()
if (user.handle !== 'governance-owner') {
  throw new Error(`unexpected whoami handle: ${user.handle}`)
}

const initialSearch = await client.search('Source CLI Contract', 10)
if (!initialSearch.items.some((item: { slug: string }) => item.slug === 'source-cli-contract')) {
  const validation = await client.validatePublish('global', archive, 'PUBLIC', 'source-cli-contract.zip')
  if (!validation.valid || validation.resolvedSlug !== 'source-cli-contract') {
    throw new Error(`unexpected validation: ${JSON.stringify(validation)}`)
  }

  const published = await client.publish('global', archive, 'PUBLIC', 'source-cli-contract.zip')
  if (published.slug !== 'source-cli-contract' || published.version !== '1.0.0') {
    throw new Error(`unexpected publish: ${JSON.stringify(published)}`)
  }
}

const search = await client.search('Source CLI Contract', 10)
if (!search.items.some((item: { slug: string }) => item.slug === 'source-cli-contract')) {
  throw new Error(`published skill missing from search: ${JSON.stringify(search)}`)
}

const resolved = await client.resolve('global', 'source-cli-contract')
if (resolved.version !== '1.0.0' || !resolved.fingerprint) {
  throw new Error(`unexpected resolve: ${JSON.stringify(resolved)}`)
}

const checked = await fetch(
  `${registry}/api/cli/v1/skills/global/source-cli-contract/check?version=1.0.0&fingerprint=${resolved.fingerprint}`,
  { headers: { Authorization: `Bearer ${token}` } },
).then(response => response.json())
if (!checked.data?.upToDate || checked.data?.fingerprint !== resolved.fingerprint) {
  throw new Error(`CLI check contract failed: ${JSON.stringify(checked)}`)
}

const download = await client.download('global', 'source-cli-contract', '1.0.0')
if (download.headers.get('content-type') !== 'application/zip' || (await download.arrayBuffer()).byteLength === 0) {
  throw new Error('download contract failed')
}

const wellKnown = await fetch(`${registry}/.well-known/clawhub.json`).then(response => response.json())
if (wellKnown.apiBase !== '/api/v1') {
  throw new Error(`unexpected well-known response: ${JSON.stringify(wellKnown)}`)
}

const clawSearch = await fetch(`${registry}/api/v1/search?q=Source%20CLI%20Contract`).then(response => response.json())
if (!clawSearch.results?.some((item: { slug: string }) => item.slug === 'source-cli-contract')) {
  throw new Error(`ClawHub search contract failed: ${JSON.stringify(clawSearch)}`)
}

const clawList = await fetch(`${registry}/api/v1/skills?limit=100`).then(response => response.json())
if (!clawList.items?.some((item: { slug: string }) => item.slug === 'source-cli-contract')) {
  throw new Error(`ClawHub list contract failed: ${JSON.stringify(clawList)}`)
}

console.log('source CLI and ClawHub compatibility contract passed')
