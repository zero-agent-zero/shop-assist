// Fails when the locale files disagree, when code uses a missing key, or when
// Persian text is written directly in source instead of the locale files.
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join } from 'node:path'

const root = new URL('../src/', import.meta.url).pathname
const flatten = (node, prefix = '') => Object.entries(node).flatMap(([key, value]) =>
  typeof value === 'string' ? [prefix + key] : flatten(value, prefix + key + '.'))
const load = name => new Set(flatten(JSON.parse(readFileSync(join(root, 'i18n/locales', name + '.json'), 'utf8'))))
const en = load('en')
const fa = load('fa')
const problems = []
for (const key of en) if (!fa.has(key)) problems.push(`fa.json is missing ${key}`)
for (const key of fa) if (!en.has(key)) problems.push(`en.json is missing ${key}`)

const files = []
const walk = dir => readdirSync(dir).forEach(name => {
  const path = join(dir, name)
  if (statSync(path).isDirectory()) walk(path)
  else if (/\.(tsx?|css)$/.test(name)) files.push(path)
})
walk(root)
const persian = /[؀-ۿ]/
for (const file of files) {
  const text = readFileSync(file, 'utf8')
  text.split('\n').forEach((line, index) => {
    // Character ranges in regular expressions are allowed; words are not.
    if (persian.test(line.replace(/\[[^\]]*\]/g, ''))) problems.push(`${file.slice(root.length)}:${index + 1} has Persian text; move it to the locale files`)
  })
  for (const match of text.matchAll(/\bt\(\s*'([^'`]+)'/g)) {
    if (!en.has(match[1])) problems.push(`${file.slice(root.length)} uses missing key ${match[1]}`)
  }
  for (const match of text.matchAll(/\btp\(\s*'([^'`]+)'/g)) {
    if (!en.has(match[1] + '_one') || !en.has(match[1] + '_other')) problems.push(`${file.slice(root.length)} uses missing plural ${match[1]}`)
  }
}
if (problems.length) {
  console.error(problems.join('\n'))
  process.exit(1)
}
console.log(`i18n ok: ${en.size} keys in each locale, ${files.length} source files checked`)
