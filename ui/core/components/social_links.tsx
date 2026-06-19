import { Tooltip } from 'bootstrap';
// eslint-disable-next-line @typescript-eslint/no-unused-vars
import { element } from 'tsx-vanilla';

import { Component } from './component';

export class SocialLinks extends Component {
	static buildDiscordLink(): Element {
		const anchor = (
			<a
				href="https://discord.gg/fZEEfHqUHn"
				target="_blank"
				className="discord-link link-alt"
				dataset={{ bsToggle: 'tooltip', bsTitle: 'Join us on Discord' }}>
				<i className="fab fa-discord fa-lg" />
			</a>
		);
		Tooltip.getOrCreateInstance(anchor);
		return anchor;
	}

	static buildGitHubLink(): Element {
		const anchor = (
			<a
				href="https://github.com/Poli93/poli93.github.io/releases"
				target="_blank"
				className="github-link link-alt"
				dataset={{ bsToggle: 'tooltip', bsTitle: 'GitHub' }}>
				<i className="fab fa-github fa-lg" />
			</a>
		);
		Tooltip.getOrCreateInstance(anchor);
		return anchor;
	}

	static buildPatreonLink(): Element {
		const anchor = (
			<a
				href="https://discord.com/users/243787909780471818"
				target="_blank"
				className="patreon-link link-alt"
				dataset={{ bsToggle: 'tooltip', bsTitle: 'Message Me' }}>
				<i className="fab fa-envelope fa-lg" /> Contact
			</a>
		);
		Tooltip.getOrCreateInstance(anchor);
		return anchor;
	}
}
