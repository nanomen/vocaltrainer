const libraryName = 'vocaltrainer-library';
const migrationKey = 'previous-library-imported';
let connection;

function result(request) {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
}

function complete(transaction) {
  return new Promise((resolve, reject) => {
    transaction.oncomplete = () => resolve();
    transaction.onabort = () => reject(transaction.error);
  });
}

function open() {
  if (!connection) {
    const request = indexedDB.open(libraryName, 1);
    request.onupgradeneeded = () => {
      request.result.createObjectStore('scores', { keyPath: 'id' });
      request.result.createObjectStore('meta');
    };
    connection = result(request).then((db) => {
      db.onversionchange = () => {
        db.close();
        connection = undefined;
      };
      return db;
    }).catch((error) => {
      connection = undefined;
      throw error;
    });
  }
  return connection;
}

async function previousScores() {
  // Opening a missing database starts an upgrade. Abort it so fresh installs
  // never leave an empty database under the previous application's name.
  const request = indexedDB.open('unison-library');
  let missing = false;
  request.onupgradeneeded = () => {
    missing = true;
    request.transaction.abort();
  };
  let previous;
  try {
    previous = await result(request);
  } catch (error) {
    if (missing && error.name === 'AbortError') return [];
    throw error;
  }
  try {
    if (!previous.objectStoreNames.contains('scores')) return [];
    const scores = previous.transaction('scores').objectStore('scores');
    if (scores.keyPath !== 'id') return [];
    return await result(scores.getAll());
  } finally {
    previous.close();
  }
}

async function migrateScores(db) {
  const meta = db.transaction('meta').objectStore('meta');
  if (await result(meta.get(migrationKey))) return;
  const previous = await previousScores();

  // Commit the marker and the copy together. Serialize with saves and other
  // tabs, so an existing record always wins and a failed copy can be retried.
  const tx = db.transaction(['scores', 'meta'], 'readwrite');
  const scores = tx.objectStore('scores');
  const flags = tx.objectStore('meta');
  const check = flags.get(migrationKey);
  check.onsuccess = () => {
    if (check.result) return;
    const keys = scores.getAllKeys();
    keys.onsuccess = () => {
      const existing = new Set(keys.result);
      for (const score of previous) {
        if (typeof score.id === 'string' && Array.isArray(score.parts) && !existing.has(score.id)) {
          scores.add(score);
        }
      }
      flags.put(true, migrationKey);
    };
  };
  return complete(tx);
}

export async function savedScores() {
  const db = await open();
  try {
    await migrateScores(db);
  } catch (error) {
    // The active library stays usable if the previous database is unavailable.
    console.warn('Не удалось перенести прежнюю библиотеку партий.', error);
  }
  return result(db.transaction('scores').objectStore('scores').getAll());
}

export async function saveScore(score) {
  const db = await open();
  const tx = db.transaction('scores', 'readwrite');
  tx.objectStore('scores').put(score);
  await complete(tx);
}
