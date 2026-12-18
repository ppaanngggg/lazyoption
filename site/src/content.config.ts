import { defineCollection, z } from 'astro:content'
import { glob } from 'astro/loaders'

const blog = defineCollection({
  loader: glob({ pattern: '**/*.md', base: './src/content/blog' }),
  schema: z.object({
    title: z.string(),
    description: z.string(),
    pubDate: z.coerce.date(),
    category: z.enum(['Engineering', 'Quant & Research', 'Guides']),
    tags: z.array(z.string()),
    readingTime: z.string(),
  }),
})

export const collections = { blog }
