// The icon beside an item or enchant in the gear tab that holds its notices: a warning triangle when any
// notice is a warning, an info circle otherwise. Ported from wowsims/forever's ItemNoticeIcon.
import tippy from 'tippy.js';
import { element, fragment } from 'tsx-vanilla';

import { enchantNotices, GearNotice, GearNoticeKind, isWarning, itemNotices, setBonusNotices } from '../constants/item_notices';
import { Spec } from '../proto/common';

export interface ItemNoticeSubject {
	itemId?: number;
	// The item's setName, for its set bonus notices.
	setName?: string;
	enchantEffectId?: number;
}

const KIND_LABELS: Record<GearNoticeKind, string> = {
	[GearNoticeKind.NotImplemented]: 'Not yet implemented:',
	[GearNoticeKind.PartlyImplemented]: 'Not fully supported:',
	[GearNoticeKind.Untested]: 'Warmane validation needed:',
	[GearNoticeKind.DiffersFromWarmane]: 'Differs from Warmane:',
	[GearNoticeKind.Info]: '',
};

const noticeLine = (notice: GearNotice) => {
	const label = KIND_LABELS[notice.kind];
	return (
		<span className="item-notice-line">
			{label && <strong>{label}</strong>}
			{label ? ` ${notice.text}` : notice.text}
		</span>
	);
};

const noticeContent = (own: GearNotice[], set: Array<[number, GearNotice[]]>): HTMLElement => {
	const setWarns = set.some(([, notices]) => notices.some(isWarning));
	return (
		<div className="item-notice-tooltip">
			{own.map(notice => (
				<p>{noticeLine(notice)}</p>
			))}
			{set.length > 0 && (
				<>
					<p className="mb-1">{setWarns ? 'This item set has the following warnings:' : 'Item set notes:'}</p>
					<ul>
						{set.map(([pieces, notices]) => (
							<li>
								{`${pieces}-piece: `}
								{notices.map((notice, i) => (
									<>
										{i > 0 && ' '}
										{noticeLine(notice)}
									</>
								))}
							</li>
						))}
					</ul>
				</>
			)}
		</div>
	) as HTMLElement;
};

// The icon for the subject's notices, or null when it has none for the spec.
export const createItemNoticeIcon = (spec: Spec, subject: ItemNoticeSubject): HTMLElement | null => {
	const own = [
		...(subject.itemId ? itemNotices(subject.itemId, spec) : []),
		...(subject.enchantEffectId ? enchantNotices(subject.enchantEffectId, spec) : []),
	];
	const set = subject.setName ? setBonusNotices(subject.setName, spec) : [];
	if (!own.length && !set.length) return null;
	return noticeIcon(noticeContent(own, set), own.some(isWarning) || set.some(([, notices]) => notices.some(isWarning)));
};

// The icon for a talent's notices, or null when it has none.
export const createNoticeIcon = (notices: GearNotice[]): HTMLElement | null =>
	notices.length ? noticeIcon(noticeContent(notices, []), notices.some(isWarning)) : null;

const noticeIcon = (content: HTMLElement, warns: boolean): HTMLElement => {
	const icon = (
		<button
			type="button"
			className={`item-notice-icon btn btn-link p-0 ${warns ? 'item-notice-warning warning link-warning' : 'item-notice-info'}`}
			attributes={{ 'aria-label': warns ? 'Warnings' : 'Additional information' }}>
			<i className={`fas ${warns ? 'fa-triangle-exclamation' : 'fa-circle-info'}`}></i>
		</button>
	) as HTMLButtonElement;
	// Clicking shows the notices; it must not open the picker or select a row underneath.
	// Nor add a talent point: the talent picker counts on mousedown and touchstart.
	for (const type of ['click', 'mousedown', 'contextmenu', 'touchstart', 'touchend']) {
		icon.addEventListener(type, event => {
			event.preventDefault();
			event.stopPropagation();
		});
	}

	tippy(icon, {
		content,
		interactive: true,
		appendTo: () => document.body,
		placement: 'top',
		maxWidth: 420,
		theme: 'item-notice',
	});
	return icon;
};

// Puts the subject's notice icon in the slot, in place of the one before.
export const renderItemNoticeIcon = (slot: HTMLElement, spec: Spec, subject: ItemNoticeSubject | null) => {
	slot.querySelectorAll<HTMLElement & { _tippy?: { destroy: () => void } }>('.item-notice-icon').forEach(icon => icon._tippy?.destroy());
	const icon = subject ? createItemNoticeIcon(spec, subject) : null;
	slot.replaceChildren(...(icon ? [icon] : []));
};
