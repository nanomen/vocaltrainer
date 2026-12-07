import assert from 'node:assert/strict';
import test from 'node:test';
import { IDBFactory } from 'fake-indexeddb';

const previousName = 'unison-library';

async function writePrevious(...scores) {
  const request = indexedDB.open(previousName, 1);
  request.onupgradeneeded = () => request.result.createObjectStore('scores', { keyPath: 'id' });
  const db = await new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
  try {
    const tx = db.transaction('scores', 'readwrite');
    for (const score of scores) tx.objectStore('scores').put(score);
    await new Promise((resolve, reject) => {
      tx.oncomplete = resolve;
      tx.onabort = () => reject(tx.error);
    });
  } finally {
    db.close();
  }
}

test('a fresh install creates only the vocaltrainer library', async () => {
  globalThis.indexedDB = new IDBFactory();
  const { savedScores } = await import('./library.js?fresh');
  assert.deepEqual(await savedScores(), []);
  assert.deepEqual((await indexedDB.databases()).map((db) => db.name), ['vocaltrainer-library']);
});

test('tabs import old scores once and preserve newer records with the same ID', async () => {
  globalThis.indexedDB = new IDBFactory();
  const old = { id: 'a', title: 'Первая партия', parts: [] };
  const shared = { id: 'b', title: 'Вторая партия', parts: [] };
  const updated = { ...shared, title: 'Новая редакция' };
  await writePrevious(old, shared);
  const first = await import('./library.js?first-tab');
  const second = await import('./library.js?second-tab');
  await first.saveScore(updated);
  for (const scores of await Promise.all([first.savedScores(), second.savedScores()])) {
    assert.deepEqual(scores, [old, updated]);
  }
  await writePrevious({ ...old, id: 'c' });
  assert.deepEqual(await second.savedScores(), [old, updated]);
});
