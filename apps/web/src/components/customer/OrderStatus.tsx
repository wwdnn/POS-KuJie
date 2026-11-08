import { formatRupiah, type Order } from '@/lib/api';

type Props = { order: Order; seconds: number; busy: boolean; open: boolean; onBack: () => void; ordersHref: string; onClaim: () => void; onRepeat: (order: Order) => void };

function Breakdown({ order }: { order: Order }) {
    const lines = order.items ?? [];
    const count = lines.reduce((sum, line) => sum + line.quantity, 0);
    return <details class="pay-detail"><summary>Rincian pesanan · {count} item</summary>
        <p>Pesanan {order.order_code} · {order.service_type === 'takeaway' ? 'Bawa pulang' : 'Makan di sini'}</p>
        <ul>{lines.map(line => <li key={line.item_id}>{line.quantity}× {line.name}<span>{formatRupiah(line.line_total_rp)}</span></li>)}
            {order.takeaway_fee_rp > 0 && <li>Biaya bawa pulang<span>{formatRupiah(order.takeaway_fee_rp)}</span></li>}</ul>
        <p><strong>Total tagihan {formatRupiah(order.total_due_rp)}</strong></p></details>;
}
function Qris({ order }: { order: Order }) {
    const pay = order.payment_instructions;
    if (!pay) return <p role="alert">QRIS belum tersedia. Hubungi kasir dan sebutkan kode {order.order_code}.</p>;
    return <div class="qr-card"><strong>QRIS</strong>
        <img src={pay.qr_url} alt={'QRIS ' + pay.merchant_name} width="240" height="240" />
        <p>Pastikan nama penerima <strong>{pay.merchant_name}</strong>.</p>
        <a class="btn-quiet" href={pay.qr_url} download={'qris-' + order.order_code + '.png'}>Simpan QRIS</a></div>;
}
function HowTo() {
    return <details class="pay-detail"><summary>Cara bayar dari HP ini</summary><ol>
        <li>Buka aplikasi bank atau dompet digital, pilih bayar dengan QRIS.</li>
        <li>Pindai dari perangkat lain, atau pilih QR yang sudah disimpan dari galeri.</li>
        <li>Masukkan total yang tertera, lalu selesaikan pembayaran.</li>
        <li>Kembali ke halaman ini dan tekan Saya sudah bayar.</li></ol></details>;
}
export function OrderStatus({ order, seconds, busy, open, onBack, ordersHref, onClaim, onRepeat }: Props) {
    const expired = order.order_status === 'expired' || order.order_status === 'cancelled' || (seconds === 0 && order.payment_status !== 'not_found' && order.order_status === 'awaiting_payment');
    return <section class="checkout-sheet" aria-label="Status pembayaran"><button onClick={onBack}>← Kembali ke menu</button> <a href={ordersHref}>Pesanan Saya</a>
        {order.payment_status === 'verified' ? <div role="status"><h1>Pembayaran berhasil</h1>{order.queue_number ? <p>Nomor antrean: <strong>{order.queue_number}</strong></p> : <p>Menunggu nomor antrean</p>}<Breakdown order={order} /></div>
        : order.order_status === 'awaiting_verification' ? <div role="status"><h1>Pembayaranmu sedang diperiksa</h1><p>Kasir akan mencocokkan uang masuk. Kamu tidak perlu membayar ulang.</p><p>Menunggu verifikasi kasir. Nomor antrean muncul setelah pembayaran dinyatakan sah.</p><Breakdown order={order} /></div>
        : expired ? <div role="status"><h1>Waktu pembayaran habis</h1><p>Tagihan ini tidak bisa dibayar lagi.</p>
            <details class="pay-detail" open><summary>Sudah terlanjur bayar?</summary><p>Tunjukkan kode <strong>{order.order_code}</strong> ke kasir. Jangan bayar ulang.</p></details>
            <button disabled={!open} onClick={() => onRepeat(order)}>Pesan ulang</button></div>
        : <><h1>Pembayaran</h1><p>Total pembayaran</p><p class="amount" aria-label={'Total pembayaran ' + formatRupiah(order.total_due_rp)}>{formatRupiah(order.total_due_rp)}</p><p>Bayar sesuai nominal yang tertera.</p>
            {order.payment_status !== 'not_found' && <p role="timer" aria-live="off">Bayar dalam {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}</p>}
            {order.payment_status === 'partial' && <p>Sisa pembayaran {formatRupiah(order.remaining_due_rp)}</p>}
            {order.payment_status === 'not_found' && <p>Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.</p>}
            <Qris order={order} /><HowTo /><Breakdown order={order} />
            <button disabled={busy} onClick={onClaim}>Saya sudah bayar</button></>}
    </section>;
}
