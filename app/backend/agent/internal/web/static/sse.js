import { ApiError } from './common.js';

// events reads server-sent events as the agent writes them: an event name and
// one line of JSON; lines that start with a colon only keep the connection
// open. A connection that breaks throws ApiError Network.
export async function* events(response) {
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = '';
  try {
    for (;;) {
      const { done, value } = await reader.read().catch((e) => {
        throw e.name === 'AbortError' ? e : new ApiError('Network');
      });
      if (done) return;
      buffer += value;
      const blocks = buffer.split('\n\n');
      buffer = blocks.pop(); // not complete yet
      for (const block of blocks) {
        let name = '';
        let data = '';
        for (const line of block.split('\n')) {
          if (line.startsWith('event: ')) name = line.slice(7);
          else if (line.startsWith('data: ')) data = line.slice(6);
        }
        if (name) yield { name, data: JSON.parse(data) };
      }
    }
  } finally {
    reader.cancel().catch(() => {});
  }
}
