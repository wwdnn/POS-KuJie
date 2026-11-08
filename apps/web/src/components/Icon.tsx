import { ICONS, type IconName } from '@/components/icons';
export type { IconName };

// Markup sama dengan hasil lucide di mockup. Class tambahan dipakai CSS mockup (mis. kj-sprout).
export function Icon({ name, class: extra }: { name: IconName; class?: string }) {
    return <svg class={'lucide lucide-' + name + (extra ? ' ' + extra : '')} data-lucide={name} xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" dangerouslySetInnerHTML={{ __html: ICONS[name] }} />;
}
