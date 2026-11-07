// Polling berkala tanpa tumpang tindih: tick dilewati selama panggilan sebelumnya belum selesai. Mengembalikan fungsi berhenti.
export function poll(task: () => Promise<unknown>, intervalMs: number): () => void {
    let running = false;
    const timer = setInterval(() => {
        if (running) return;
        running = true;
        task().catch(() => undefined).finally(() => { running = false; });
    }, intervalMs);
    return () => clearInterval(timer);
}
