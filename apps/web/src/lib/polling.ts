// Polling berkala tanpa tumpang tindih. Task yang menolak (offline/error) melipatgandakan jeda sampai 60 dtk, sukses mengembalikannya. Mengembalikan fungsi berhenti.
export function poll(task: () => Promise<unknown>, intervalMs: number, maxMs = 60000): () => void {
    let timer: ReturnType<typeof setTimeout>;
    let stopped = false;
    const next = (delay: number) => {
        timer = setTimeout(() => {
            if (stopped) return;
            Promise.resolve().then(task).then(() => !stopped && next(intervalMs), () => !stopped && next(Math.min(delay * 2, maxMs)));
        }, delay);
    };
    next(intervalMs);
    return () => { stopped = true; clearTimeout(timer); };
}
