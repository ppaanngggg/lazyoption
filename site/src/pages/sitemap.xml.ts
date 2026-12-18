import { getCollection } from 'astro:content'
import type { APIRoute } from 'astro'

const escapeXml = (value: string) =>
  value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&apos;')

const toIsoDate = (date: Date) => date.toISOString().slice(0, 10)

export const GET: APIRoute = async ({ site }) => {
  const baseUrl = (site ?? new URL('https://lazyoption.com')).toString().replace(/\/+$/, '')

  const posts = (await getCollection('blog')).sort(
    (a, b) => b.data.pubDate.valueOf() - a.data.pubDate.valueOf(),
  )

  const latestDate = posts.length > 0 ? toIsoDate(posts[0].data.pubDate) : toIsoDate(new Date())

  const entries = [
    {
      loc: `${baseUrl}/`,
      lastmod: latestDate,
      changefreq: 'weekly',
      priority: '1.0',
    },
    {
      loc: `${baseUrl}/blog`,
      lastmod: latestDate,
      changefreq: 'weekly',
      priority: '0.8',
    },
    ...posts.map((post) => ({
      loc: `${baseUrl}/blog/${post.id}`,
      lastmod: toIsoDate(post.data.pubDate),
      changefreq: 'monthly',
      priority: '0.7',
    })),
  ]

  const body = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${entries
  .map(
    (entry) => `  <url>
    <loc>${escapeXml(entry.loc)}</loc>
    <lastmod>${entry.lastmod}</lastmod>
    <changefreq>${entry.changefreq}</changefreq>
    <priority>${entry.priority}</priority>
  </url>`,
  )
  .join('\n')}
</urlset>
`

  return new Response(body, {
    headers: {
      'Content-Type': 'application/xml; charset=utf-8',
    },
  })
}
