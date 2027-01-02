// leak.mjs <word> <history.json>...: looks for the word in Temporal histories, as they are and in each base64
// text in them, however deep. Prints "<events> events, <failures> failures, <n> found", where a failure is an event
// with the failure of an activity or a workflow, also of an attempt that was repeated. Exits 1 if it found the word or read nothing.
import { readFileSync } from 'node:fs'

const [word, ...files] = process.argv.slice(2)
const wanted = word.toLowerCase()
let events = 0
let failures = 0
const found = []

function look(text, where) {
  if (text.toLowerCase().includes(wanted)) found.push(where)
  for (const b64 of text.match(/[A-Za-z0-9+/_-]{8,}={0,2}/g) ?? []) {
    const inner = Buffer.from(b64, 'base64').toString('utf8')
    // Ids and names decode to noise, which is no text to look into again.
    if (/^[\x09\x0a\x0d\x20-\x7e\u00a0-\uffff]+$/.test(inner) && !inner.includes('\ufffd')) look(inner, where)
  }
}

for (const file of files) {
  const history = JSON.parse(readFileSync(file, 'utf8'))
  for (const event of (history.history ?? history).events) {
    events++
    const text = JSON.stringify(event)
    if (/"(failure|lastFailure)":\{/.test(text)) failures++
    look(text, `event ${event.eventId}, ${event.eventType}`)
  }
}
console.log(`${events} events, ${failures} failures, ${found.length} found${found.length ? ': ' + found.slice(0, 3).join('; ') : ''}`)
process.exit(events === 0 || found.length ? 1 : 0)
