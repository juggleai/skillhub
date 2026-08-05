const SOURCE_URL = 'https://www.skillhub.club/rankings'
const registry = process.env.SKILLHUB_IMPORT_REGISTRY ?? 'http://127.0.0.1:18080'
const token = process.env.SKILLHUB_IMPORT_TOKEN

if (!token) {
  throw new Error('SKILLHUB_IMPORT_TOKEN is required')
}

interface RankedSkill {
  rank: number
  pageSlug: string
  name: string
  content: string
  summary: string
  category: string
  sourceRepository: string
  sourcePath: string
}

function decodeFlight(html: string): string {
  return [...html.matchAll(/self\.__next_f\.push\(\[1,("(?:\\.|[^"\\])*")\]\)<\/script>/gs)]
    .map(match => JSON.parse(match[1]!) as string)
    .join('')
}

function rankingSlugs(html: string): string[] {
  const flight = decodeFlight(html)
  const candidates = [
    ...[...html.matchAll(/href="\/skills\/([^"?]+)"/g)].map(match => match[1]!),
    ...[...flight.matchAll(/href":"\/skills\/([^"?]+)"/g)].map(match => match[1]!),
  ]
  return [...new Set(candidates)].slice(0, 50)
}

interface FlightTextRecord {
  id: string
  value: string
}

function textRecords(flight: string): FlightTextRecord[] {
  const records: FlightTextRecord[] = []
  // TIPS: Next Flight 的 T 记录长度是 UTF-8 字节数，不能按 JavaScript 字符数截取。
  for (const match of flight.matchAll(/(?:^|\n)([0-9a-z]+):T([0-9a-f]+),/g)) {
    const byteLength = Number.parseInt(match[2]!, 16)
    const start = match.index + match[0].length
    const value = Buffer.from(flight.slice(start), 'utf8').subarray(0, byteLength).toString('utf8')
    records.push({ id: match[1]!, value })
  }
  return records
}

function pageMetadata(html: string, pageSlug: string, rank: number): RankedSkill {
  const flight = decodeFlight(html)
  const records = textRecords(flight)
  const contentRecordID = flight.match(/"skillMdRaw":"\$([0-9a-z]+)"/)?.[1]
  // TIPS: 优先跟随页面的 skillMdRaw 引用；兼容旧页面没有引用、仅携带完整 SKILL.md 的情况。
  const content = records.find(record => record.id === contentRecordID)?.value
    ?? records.find(record => record.value.startsWith('---\nname:'))?.value
  if (!content) {
    throw new Error(`SKILL.md not found for ${pageSlug}`)
  }
  const name = content.match(/^name:\s*["']?([^\n"']+)["']?\s*$/m)?.[1]?.trim()
    ?? flight.match(/"skillName":"([^"\\]+)"/)?.[1]
    ?? html.match(/<title>([^<]+?)\s+-\s+Claude Skill/)?.[1]?.trim()
  if (!name) {
    throw new Error(`skill name not found for ${pageSlug}`)
  }
  const summary = flight.match(/"summary":"((?:\\.|[^"\\])*)"/)?.[1]
  const category = flight.match(/"category":"([^"\\]+)"/)?.[1] ?? 'imported'
  const source = flight.match(/"repoUrl":"([^"\\]+)","skillPath":"([^"\\]+)"/)
  return {
    rank,
    pageSlug,
    name,
    content,
    summary: summary ? JSON.parse(`"${summary}"`) : `Ranked SkillHub source skill #${rank}`,
    category,
    sourceRepository: source?.[1] ?? '',
    sourcePath: source?.[2] ?? '',
  }
}

function slugify(value: string): string {
  return value.normalize('NFKD').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
}

function prepareSkillMd(skill: RankedSkill, usedSlugs: Set<string>): { content: string; slug: string } {
  let uniqueName = skill.name
  let slug = slugify(uniqueName)
  if (!slug || usedSlugs.has(slug)) {
    uniqueName = `${skill.name}-${skill.rank}`
    slug = slugify(uniqueName)
  }
  usedSlugs.add(slug)
  if (!skill.content.startsWith('---\n')) {
    return {
      content: `---\nname: ${uniqueName}\ndescription: ${JSON.stringify(skill.summary)}\nversion: 1.0.0\n---\n\n${skill.content}`,
      slug,
    }
  }
  let content = skill.content.replace(/^name:\s*.*$/m, `name: ${uniqueName}`)
  const frontmatterEnd = content.indexOf('\n---', 4)
  if (frontmatterEnd < 0) {
    throw new Error(`invalid frontmatter for ${skill.pageSlug}`)
  }
  if (!/^version:\s*.+$/m.test(content.slice(0, frontmatterEnd))) {
    content = `${content.slice(0, frontmatterEnd)}\nversion: 1.0.0${content.slice(frontmatterEnd)}`
  }
  return { content, slug }
}

async function fetchWithRetry(url: string): Promise<string> {
  let lastError: unknown
  for (let attempt = 1; attempt <= 3; attempt++) {
    try {
      const response = await fetch(url, { headers: { 'User-Agent': 'Juggle-SkillHub-Data-Import/1.0' } })
      if (!response.ok) {
        throw new Error(`HTTP ${response.status}`)
      }
      return await response.text()
    } catch (error) {
      lastError = error
      await Bun.sleep(attempt * 500)
    }
  }
  throw lastError
}

async function mapLimit<T, R>(values: T[], limit: number, action: (value: T, index: number) => Promise<R>): Promise<R[]> {
  const results = new Array<R>(values.length)
  let cursor = 0
  await Promise.all(Array.from({ length: limit }, async () => {
    while (cursor < values.length) {
      const index = cursor++
      results[index] = await action(values[index]!, index)
    }
  }))
  return results
}

async function publish(skill: RankedSkill, content: string): Promise<void> {
  const source = [
    `# Imported source`,
    ``,
    `- Ranking: ${skill.rank}`,
    `- Ranking page: ${SOURCE_URL}`,
    `- SkillHub source page: https://www.skillhub.club/skills/${skill.pageSlug}`,
    `- Category: ${skill.category}`,
    `- Repository: ${skill.sourceRepository || 'not provided'}`,
    `- Source path: ${skill.sourcePath || 'not provided'}`,
    ``,
    skill.summary,
  ].join('\n')
  const form = new FormData()
  form.append('payload', JSON.stringify({ namespace: 'global', slug: skill.pageSlug, displayName: skill.name, version: '1.0.0' }))
  form.append('files', new Blob([content], { type: 'text/markdown' }), 'SKILL.md')
  form.append('files', new Blob([source], { type: 'text/markdown' }), 'SOURCE.md')
  const response = await fetch(`${registry}/api/v1/skills`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}` },
    body: form,
  })
  if (!response.ok) {
    throw new Error(`${skill.pageSlug}: HTTP ${response.status} ${await response.text()}`)
  }
}

const rankingHTML = await fetchWithRetry(SOURCE_URL)
const slugs = rankingSlugs(rankingHTML)
if (slugs.length !== 50) {
  throw new Error(`expected 50 ranking entries, found ${slugs.length}`)
}

const skills = await mapLimit(slugs, 5, async (pageSlug, index) => {
  const html = await fetchWithRetry(`https://www.skillhub.club/skills/${pageSlug}`)
  const skill = pageMetadata(html, pageSlug, index + 1)
  console.log(`fetched ${skill.rank}/50 ${skill.name}`)
  return skill
})

const usedSlugs = new Set<string>()
for (const skill of skills) {
  const prepared = prepareSkillMd(skill, usedSlugs)
  await publish(skill, prepared.content)
  console.log(`published ${skill.rank}/50 global/${prepared.slug}`)
}

console.log(JSON.stringify({ source: SOURCE_URL, imported: skills.length, registry }))
