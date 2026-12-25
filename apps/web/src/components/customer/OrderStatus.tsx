import { goBack } from '@/lib/routes';
import { useEffect, useState } from 'preact/hooks';
import { formatRupiah, type Order, type ReceiptPayment } from '@/lib/api';
import { delivered, isVerifying, methodLabel, refundLine, summarize } from '@/lib/orderView';
import { Dialog } from '@/components/Dialog';
import { Icon } from '@/components/Icon';
import { Notices, type Notice } from '@/components/State';

type Lines = NonNullable<Order['items']>;
type Load = (orderId: string) => Promise<ReceiptPayment[]>;
type Props = { order: Order; removed?: Lines; seconds: number; busy: boolean; open: boolean; notices: Notice[]; ordersHref: string; onClaim: () => void; onRepeat: (order: Order) => void; loadReceipt: Load };

const service = (order: Order) => order.service_type === 'takeaway' ? 'Bawa pulang' : order.service_type === 'reserve' ? 'Reserve' : 'Makan di sini';
const lineChoices = (line: NonNullable<Order['items']>[number]) => line.options.map(option => option.name).join(' · ');

function Breakdown({ order }: { order: Order }) {
    const lines = order.items ?? [];
    const count = lines.reduce((sum, line) => sum + line.quantity, 0);
    const subtotal = lines.reduce((sum, line) => sum + line.line_total_rp, 0);
    return <details class="kpay-receipt"><summary><span class="kpay-accordion-icon"><Icon name="shopping-bag" /></span><span>Rincian pesanan <small>{count} item</small></span><Icon name="chevron-down" /></summary>
        <div class="kpay-context"><span>Pesanan {order.order_code}</span><span id="kpay-service">{service(order)}</span></div>
        <div>{lines.map(line => <div class="kpay-order-line" key={line.item_id}><div><span>{line.quantity} × {line.name}</span><strong>{formatRupiah(line.line_total_rp)}</strong></div>{lineChoices(line) && <p>{lineChoices(line)}</p>}{line.notes && <p>Catatan: {line.notes}</p>}</div>)}</div>
        <div class="kpay-summary-row"><span>Subtotal</span><strong>{formatRupiah(subtotal)}</strong></div>
        {order.takeaway_fee_rp > 0 && <div class="kpay-summary-row"><span>Biaya bawa pulang · 1×</span><strong>{formatRupiah(order.takeaway_fee_rp)}</strong></div>}
        <div class="kpay-summary-row kpay-final"><strong>Total tagihan</strong><strong>{formatRupiah(order.total_due_rp)}</strong></div></details>;
}
function LateHelp({ order }: { order: Order }) {
    const [shown, setShown] = useState(false);
    return <><button type="button" class="kpay-late-help" onClick={() => setShown(true)}><span>Sudah terlanjur bayar?<small>Ketuk untuk lihat langkahnya</small></span><b aria-hidden="true">→</b></button>
        {shown && <Dialog class="kpay-late-dialog" labelledBy="kpay-late-title" onClose={() => setShown(false)}><div class="kpay-late-top"><span><Icon name="badge-alert" /></span><button type="button" class="kpay-late-close" aria-label="Tutup panduan pembayaran terlambat" onClick={() => setShown(false)}>×</button></div>
            <h3 aria-level={2} id="kpay-late-title">Sudah terlanjur bayar?</h3><p><strong>Jangan bayar ulang.</strong> Minta bantuan kasir untuk memeriksa pembayaranmu.</p><div class="kpay-late-code"><span>Tunjukkan kode pesanan</span><strong>{order.order_code}</strong></div>
            <ol><li>Tunjukkan <strong>detail transaksi</strong>: nominal, waktu, dan referensi pembayaran.</li><li>Kasir memeriksa uang masuk dan <strong>ketersediaan menu</strong>.</li><li>Pesanan dipenuhi jika memungkinkan. Jika tidak, kasir menangani <strong>pengembalian dana</strong>.</li></ol>
            <button type="button" class="kpay-late-understood" onClick={() => setShown(false)}>Mengerti</button></Dialog>}</>;
}
function Qris({ order }: { order: Order }) {
    const pay = order.payment_instructions;
    if (!pay) return <p class="kpay-notice" role="alert">QRIS belum tersedia. Hubungi kasir dan sebutkan kode <b>{order.order_code}</b>.</p>;
    return <><div class="kpay-qr-card"><div class="kpay-qr-heading"><strong>QRIS</strong></div><img src={pay.qr_url} alt={'QRIS ' + pay.merchant_name} /><strong class="kpay-merchant">{pay.merchant_name}</strong><p>Pastikan nama penerima sesuai.</p></div>
        <a class="kpay-save" href={pay.qr_url} download={'qris-' + order.order_code + '.png'}><Icon name="download" />Simpan QRIS</a></>;
}
function Removed({ lines, cancelled = false }: { lines: Lines; cancelled?: boolean }) {
    if (lines.length === 0) return null;
    return <div class="kpay-removed" role="status"><strong>Menu ini tidak tersedia dan dikeluarkan:</strong><ul>{lines.map(line => <li key={line.item_id}><span>{line.quantity} × {line.name}</span><s>{formatRupiah(line.line_total_rp)}</s></li>)}</ul>{!cancelled && <p>Total di bawah sudah dihitung ulang.</p>}</div>;
}
function Kitchen({ order, notices, ordersHref }: { order: Order; notices: Notice[]; ordersHref: string }) {
    return <><header class="kpay-header"><a class="kpay-header-icon" href={ordersHref} onClick={goBack} aria-label="Lihat pesanan saya"><Icon name="arrow-left" /></a><div><small>Pesanan reserve</small><h1>Menunggu dapur</h1></div><img class="kpay-header-mascot" src="/img/mascot-verify.webp" alt="" /></header>
        <div class="kpay-body"><Notices items={notices} /><div class="kpay-state" role="status"><img class="kpay-verification-mascot" src="/img/mascot-verify.webp" alt="Maskot Ku Jie mengajak menunggu dengan sabar" /><span class="kpay-state-badge">Menunggu konfirmasi dapur</span><h3 aria-level={2}>Dapur sedang memeriksa menu</h3><p>Kamu belum perlu membayar. Halaman ini otomatis berubah saat dapur selesai memeriksa.</p><div class="kpay-state-note">Pesanan {order.order_code}. Jika ada menu yang tidak tersedia, kami tampilkan di sini beserta total barunya.</div></div><Breakdown order={order} /></div>
        <footer class="kpay-footer"><p>Tidak ada pembayaran yang diminta sebelum dapur mengonfirmasi.</p></footer></>;
}
function Pay({ order, removed = [], seconds, busy, notices, ordersHref, onClaim }: Pick<Props, 'order' | 'removed' | 'seconds' | 'busy' | 'notices' | 'ordersHref' | 'onClaim'>) {
    const notFound = order.payment_status === 'not_found';
    return <><header class="kpay-header"><a class="kpay-header-icon" href={ordersHref} onClick={goBack} aria-label="Lihat pesanan saya"><Icon name="arrow-left" /></a><div><small>Satu langkah lagi</small><h1>Pembayaran</h1></div><img class="kpay-header-mascot" src="/img/mascot-pay.webp" alt="Maskot Ku Jie membawa QRIS" /></header>
        <div class="kpay-body"><Notices items={notices} /><Removed lines={removed} />
            <div class="kpay-amount"><span>Total pembayaran</span><strong aria-label={'Total pembayaran ' + formatRupiah(order.total_due_rp)}>{formatRupiah(order.total_due_rp)}</strong><small>Bayar sesuai nominal yang tertera.</small></div>
            {order.payment_status === 'partial' && <p class="kpay-notice" role="status">Sisa pembayaran {formatRupiah(order.remaining_due_rp)}</p>}
            {notFound ? <p class="kpay-notice" role="status">Jika merasa sudah bayar, hubungi kasir sebelum bayar lagi.</p>
                : <div class="kpay-deadline"><Icon name="timer" /><div><strong>Bayar dalam</strong></div><time role="timer" aria-live="off">{Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}</time></div>}
            <div class="kpay-action-view"><Qris order={order} />
                <details class="kpay-how"><summary><span class="kpay-accordion-icon"><Icon name="file-text" /></span><strong>Cara bayar dari HP ini</strong><Icon name="chevron-down" /></summary><ol><li>Gunakan QRIS kafe di aplikasi bank atau dompet digital. Pilih QR dari galeri jika aplikasimu mendukungnya, atau pindai dari perangkat lain.</li><li>Masukkan total yang tertera, lalu selesaikan pembayaran.</li><li>Kembali ke halaman ini dan tekan <strong>Saya sudah bayar</strong>. Siapkan detail transaksi untuk kasir.</li></ol></details></div>
            <Breakdown order={order} /></div>
        <footer class="kpay-footer"><button class="kpay-paid" type="button" disabled={busy} onClick={onClaim}>Saya sudah bayar <Icon name="arrow-right" /></button><p>Tekan setelah pembayaran berhasil di aplikasi pembayaranmu.</p></footer></>;
}
function Waiting({ order, notices, ordersHref }: { order: Order; notices: Notice[]; ordersHref: string }) {
    return <><header class="kpay-header"><a class="kpay-header-icon" href={ordersHref} onClick={goBack} aria-label="Lihat pesanan saya"><Icon name="arrow-left" /></a><div><small>Satu langkah lagi</small><h1>Pembayaran</h1></div><img class="kpay-header-mascot" src="/img/mascot-pay.webp" alt="Maskot Ku Jie membawa QRIS" /></header>
        <div class="kpay-body"><Notices items={notices} /><div class="kpay-state" role="status"><img class="kpay-verification-mascot" src="/img/mascot-verify.webp" alt="Maskot Ku Jie mengajak menunggu dengan sabar" /><span class="kpay-state-badge">Menunggu verifikasi</span><h3 aria-level={2}>Pembayaranmu sedang diperiksa</h3><p>Kasir akan mencocokkan uang masuk. Kamu tidak perlu membayar ulang.</p><div class="kpay-state-note">Menunggu verifikasi kasir. Nomor antrean muncul setelah pembayaran dinyatakan sah.</div></div><Breakdown order={order} /></div>
        <footer class="kpay-footer"><p>Konfirmasi terkirim. Pesananmu tidak kedaluwarsa saat menunggu.</p></footer></>;
}
function Expired({ order, removed = [], open, notices, ordersHref, onRepeat }: Pick<Props, 'order' | 'removed' | 'open' | 'notices' | 'ordersHref' | 'onRepeat'>) {
    const unavailable = order.service_type === 'reserve' && order.order_status === 'cancelled' && order.payment_status !== 'verified';
    return <><header class="kpay-header"><a class="kpay-header-icon" href={ordersHref} onClick={goBack} aria-label="Lihat pesanan saya"><Icon name="arrow-left" /></a><div><small>{unavailable ? 'Pesanan reserve' : 'Satu langkah lagi'}</small><h1>{unavailable ? 'Dibatalkan' : 'Pembayaran'}</h1></div><img class="kpay-header-mascot" src="/img/mascot-pay.webp" alt="Maskot Ku Jie membawa QRIS" /></header>
        <div class="kpay-body"><Notices items={notices} /><div class="kpay-state" role="status"><img class="kpay-expired-mascot" src="/img/mascot-expired.webp" alt="Maskot Ku Jie memegang jam pasir yang habis" /><span class="kpay-state-badge">{order.order_status === 'cancelled' ? 'Pesanan dibatalkan' : 'Pesanan kedaluwarsa'}</span><h3 aria-level={2}>{order.order_status === 'cancelled' ? (order.service_type === 'reserve' && order.payment_status !== 'verified' ? 'Menu tidak tersedia' : 'Pesanan dibatalkan kasir') : 'Waktu pembayaran habis'}</h3><p>{order.service_type === 'reserve' && order.order_status === 'cancelled' ? 'Dapur tidak bisa menyiapkan menu yang kamu pesan. Tidak ada pembayaran yang perlu dilakukan.' : 'Tagihan ini tidak bisa dibayar lagi.'}</p>{order.order_status === 'cancelled' && order.cancel_reason && <p>Alasan: {order.cancel_reason}</p>}{order.order_status === 'cancelled' && <Removed lines={removed} cancelled />}<div class="kpay-state-note">Sudah terlanjur bayar? Tunjukkan kode <strong>{order.order_code}</strong> ke kasir. Jangan bayar ulang.</div></div>
            {!unavailable && <LateHelp order={order} />}<Breakdown order={order} /></div>
        <footer class="kpay-footer"><button class="kpay-new" type="button" disabled={!open} onClick={() => onRepeat(order)}>Pesan ulang</button><p>{unavailable ? 'Tidak ada tagihan untuk pesanan ini.' : 'Jangan membayar tagihan yang sudah kedaluwarsa.'}</p></footer></>;
}
function Done({ order, load, ordersHref, notices }: { order: Order; load: Load; ordersHref: string; notices: Notice[] }) {
    const [payments, setPayments] = useState<ReceiptPayment[] | null>(null);
    const [failed, setFailed] = useState(false);
    useEffect(() => { if (!order.receipt_available) return; let live = true; load(order.order_id).then(p => { if (live) setPayments(p); }).catch(() => { if (live) setFailed(true); }); return () => { live = false; }; }, [order.order_id, order.receipt_available]);
    const s = summarize(order);
    const refund = refundLine(order);
    const lines = order.items ?? [];
    const subtotal = lines.reduce((sum, line) => sum + line.line_total_rp, 0);
    const first = payments?.[0];
    return <div id="ko-stage"><main id="ko-app" aria-label="Status pesanan"><div class="ko-view">
        <header class="ko-header"><a class="ko-back" href={ordersHref} onClick={goBack} aria-label="Lihat daftar pesanan saya"><Icon name="arrow-left" /></a><div><small>Pesananmu di The Kujie</small><h1>Status pesanan</h1></div><img src="/img/mascot-wave.webp" alt="Maskot Ku Jie melambaikan tangan" /></header>
        <div class="ko-body" tabIndex={0}><Notices items={notices} /><div class="ko-paid"><Icon name="badge-check" />Pembayaran lunas</div>
            <img class="ko-queue-mascot" src="/img/mascot-queue.webp" alt="" />
            <div class="ko-ticket"><small>Nomor antreanmu</small><strong class={order.queue_number ? '' : 'ko-empty-queue'}>{order.queue_number ?? 'Belum masuk antrean'}</strong><p>{order.queue_number ? 'Gunakan nomor ini saat bertanya ke staf.' : 'Menunggu nomor antrean.'}</p></div>
            <div class="ko-summary" aria-live="polite"><h3 aria-level={2}>{delivered(order) ? 'Pesanan selesai' : 'Pembayaran berhasil'}</h3><p>Pesanan: {s.progress}</p>{delivered(order) && <p>Semua makanan dan minuman sudah diserahkan. Selamat menikmati!</p>}</div>
            {refund && <div class="tf-refund"><strong>{refund}</strong>{order.refund && order.refund.total_rp > 0 && <span>{formatRupiah(order.refund.total_rp)}</span>}</div>}
            <section class="ko-receipt"><div class="ko-receipt-heading"><h3 aria-level={2}>Rincian transaksi</h3><span class="ko-paid-highlight">LUNAS</span></div><div class="ko-order-identity"><strong class="ko-order-code">{order.order_code}</strong><span class="ko-service">{service(order)}</span></div>
                <div>{lines.map(line => <div class="ko-line" key={line.item_id}><div><span>{line.quantity} × {line.name}</span><strong>{formatRupiah(line.line_total_rp)}</strong></div>{lineChoices(line) && <p>{lineChoices(line)}</p>}{line.notes && <p>Catatan: {line.notes}</p>}</div>)}</div>
                <div class="ko-money-row"><span>Subtotal</span><strong>{formatRupiah(subtotal)}</strong></div>
                {order.takeaway_fee_rp > 0 && <div class="ko-money-row"><span>Biaya bawa pulang · 1×</span><strong>{formatRupiah(order.takeaway_fee_rp)}</strong></div>}
                <div class="ko-money-row ko-total"><span>Total dibayar</span><strong>{formatRupiah(order.total_due_rp)}</strong></div>
                {failed && <p class="tf-notice" role="alert">Struk belum bisa dimuat. Coba buka lagi sebentar lagi.</p>}
                {first && <div class="ko-payment-meta"><div><span>Metode pembayaran</span><strong>{methodLabel(first.method)}</strong></div><div><span>Disahkan kasir</span><strong>{new Date(first.verified_at).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' })}</strong></div></div>}
            </section></div></div></main></div>;
}
export function OrderStatus({ order, removed, seconds, busy, open, notices, ordersHref, onClaim, onRepeat, loadReceipt }: Props) {
    if (order.payment_status === 'verified') return <Done order={order} load={loadReceipt} ordersHref={ordersHref} notices={notices} />;
    const expired = order.order_status === 'expired' || order.order_status === 'cancelled' || (seconds === 0 && order.payment_status !== 'not_found' && order.order_status === 'awaiting_payment');
    return <div id="kujie-preview"><main id="kujie-menu" aria-label="Status pembayaran"><section class={'kpay-page' + (isVerifying(order) || order.order_status === 'awaiting_kitchen' ? ' kpay-verifying' : expired ? ' kpay-expired' : '') + (order.service_type === 'takeaway' ? ' kpay-takeaway' : '')} aria-label="Pembayaran QRIS pelanggan"
        >{order.order_status === 'awaiting_kitchen' ? <Kitchen order={order} notices={notices} ordersHref={ordersHref} /> : isVerifying(order) ? <Waiting order={order} notices={notices} ordersHref={ordersHref} /> : expired ? <Expired order={order} removed={removed} open={open} notices={notices} ordersHref={ordersHref} onRepeat={onRepeat} /> : <Pay order={order} removed={removed} seconds={seconds} busy={busy} notices={notices} ordersHref={ordersHref} onClaim={onClaim} />}</section></main></div>;
}
