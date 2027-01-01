import { SimResult, SimResultFilter } from '../..//proto_utils/sim_result.js';
import { Component } from '../../components/component.js';
import { EventID, TypedEvent } from '../../typed_event.js';

export interface SimResultData {
	eventID: EventID,
	result: SimResult,
	referenceResult?: SimResult | null, 
	filter: SimResultFilter,
	// Only the reference changed since the last event: the run and the filter are the same.
	referenceOnly?: boolean,
};

export interface ResultComponentConfig {
	parent: HTMLElement,
	rootCssClass?: string,
	cssScheme?: String | null,
	resultsEmitter: TypedEvent<SimResultData | null>,
};

export abstract class ResultComponent extends Component {
	private lastSimResult: SimResultData | null;

	constructor(config: ResultComponentConfig) {
		super(config.parent, config.rootCssClass || 'result-component');
		this.lastSimResult = null;

		config.resultsEmitter.on((eventID, resultData) => {
			if (!resultData)
				return;

			this.lastSimResult = resultData;
			if (resultData.referenceOnly && !this.usesReference())
				return;
			this.onSimResult(resultData);
		});
	}

	hasLastSimResult(): boolean {
		return this.lastSimResult != null;
	}

	getLastSimResult(): SimResultData {
		if (this.lastSimResult) {
			return this.lastSimResult;
		} else {
			throw new Error('No last sim result!');
		}
	}

	// Override this in components that show the reference run, so they redraw when only the reference changes.
	protected usesReference(): boolean {
		return false;
	}

	abstract onSimResult(resultData: SimResultData): void;
}
