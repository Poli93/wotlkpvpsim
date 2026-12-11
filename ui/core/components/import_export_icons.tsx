// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element } from 'tsx-vanilla';

// A Font Awesome glyph for a format, or a site's own logo by its root-absolute path, which keeps its colours.
// Ported from wowsims/forever's import-export menus.
export type ImportExportIcon = { fa: string } | { image: string };

export const IMPORT_EXPORT_ICONS = {
	json: { fa: 'fa-solid fa-file-code' },
	link: { fa: 'fa-solid fa-link' },
	cli: { fa: 'fa-solid fa-terminal' },
	pawn: { fa: 'fa-solid fa-chess-pawn' },
	wcl: { fa: 'fa-solid fa-chart-bar' },
	addon: { image: '/wotlk/assets/img/WoW-Simulator-Icon.png' },
	wowhead: { image: '/wotlk/assets/img/wowhead_logo.png' },
	// The Sixty/Seventy/Eighty Upgrades sites share this mark.
	eightyUpgrades: { image: '/wotlk/assets/img/sixty_upgrades_logo.png' },
	// Warmane's lion on its leather tile from warmane.com, which shows up on dark backgrounds.
	warmane: { image: '/wotlk/assets/img/warmane_logo.png' },
} as const satisfies Record<string, ImportExportIcon>;

// Every glyph and logo fills the same square, so a column of them lines up.
export const importExportIconElem = (icon: ImportExportIcon): HTMLElement =>
	('image' in icon ? (
		<img src={icon.image} className="import-export-icon" alt="" />
	) : (
		<i className={`import-export-icon ${icon.fa}`}></i>
	)) as HTMLElement;

// Leads an import or export popup's title with the icon its menu entry shows, at the same size.
export const addImportExportTitleIcon = (header: HTMLElement | undefined, icon: ImportExportIcon) => {
	const titleElem = header?.querySelector('.modal-title');
	if (!titleElem) return;
	titleElem.classList.add('import-export-title');
	titleElem.prepend(importExportIconElem(icon));
};
