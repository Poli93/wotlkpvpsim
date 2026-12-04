import { REPO_NAME } from './constants/other.js'

import { ComputeStatsRequest, ComputeStatsResult } from './proto/api.js';
import { RaidSimRequest, RaidSimResult, ProgressMetrics } from './proto/api.js';
import { RaidSimRequestSplitRequest, RaidSimRequestSplitResult, RaidSimResultCombinationRequest } from './proto/api.js';
import { StatWeightsRequest, StatWeightsResult, StatWeightRequestsData, StatWeightsCalcRequest } from './proto/api.js';
import { BulkSimCandidatesResult, BulkSimRequest, BulkSimResult } from './proto/api.js';

const SIM_WORKER_URL = `/${REPO_NAME}/sim_worker.js`;

// What calls to a terminated worker pool fail with.
export class SimCancelledError extends Error {
	constructor() {
		super('The sim was cancelled.');
		this.name = 'SimCancelledError';
	}
}

export class WorkerPool {
	private workers: Array<SimWorker>;

	constructor(numWorkers: number) {
		this.workers = [];
		this.setNumWorkers(numWorkers);
	}

	// Grows or shrinks the pool. Removed workers finish their running tasks before they are terminated.
	setNumWorkers(numWorkers: number) {
		numWorkers = Math.max(1, Math.floor(numWorkers));
		while (this.workers.length < numWorkers) {
			this.workers.push(new SimWorker());
		}
		while (this.workers.length > numWorkers) {
			this.workers.pop()!.retire();
		}
	}

	getNumWorkers(): number {
		return this.workers.length;
	}

	// Stops every worker right away, mid-sim included (a running wasm sim can't be interrupted any
	// other way), and fails their pending calls with SimCancelledError. The pool can't be used after.
	terminate() {
		this.workers.forEach(worker => worker.terminate());
	}

	// Like terminate(), but puts as many fresh workers in their place, so the pool stays usable.
	restart() {
		const numWorkers = this.workers.length;
		this.terminate();
		this.workers = [];
		this.setNumWorkers(numWorkers);
	}

	// True when the workers run the sim as wasm in the browser, false for the local app's net worker.
	isWasm(): Promise<boolean> {
		return this.workers[0].isWasm();
	}

	private getLeastBusyWorker(): SimWorker {
		return this.workers.reduce(
			(curMinWorker, nextWorker) => curMinWorker.numTasksRunning <= nextWorker.numTasksRunning ?
				curMinWorker : nextWorker);
	}

	async makeApiCall(requestName: string, request: Uint8Array): Promise<Uint8Array> {
		return await this.getLeastBusyWorker().doApiCall(requestName, request, "");
	}

	async computeStats(request: ComputeStatsRequest): Promise<ComputeStatsResult> {
		const result = await this.makeApiCall('computeStats', ComputeStatsRequest.toBinary(request));
		return ComputeStatsResult.fromBinary(result);
	}

	async statWeightsAsync(request: StatWeightsRequest, onProgress: Function): Promise<StatWeightsResult> {
		console.log('Stat weights request: ' + StatWeightsRequest.toJsonString(request));
		const worker = this.getLeastBusyWorker();
		const id = worker.makeTaskId();
		// Add handler for the progress events
		worker.addPromiseFunc(id + "progress", this.newProgressHandler(id, worker, onProgress), (err) => { })

		// Now start the async sim
		const resultData = await worker.doApiCall('statWeightsAsync', StatWeightsRequest.toBinary(request), id);
		const result = ProgressMetrics.fromBinary(resultData)
		console.log('Stat weights result: ' + StatWeightsResult.toJsonString(result.finalWeightResult!));
		return result.finalWeightResult!;
	}

	// signal: see raidSimAsync.
	async bulkSimAsync(request: BulkSimRequest, onProgress: Function, signal?: AbortSignal): Promise<BulkSimResult> {
		console.log('bulk sim request: ' + BulkSimRequest.toJsonString(request, { enumAsInteger: true }));
		const worker = this.getLeastBusyWorker();
		const id = worker.makeTaskId();
		// Add handler for the progress events
		worker.addPromiseFunc(id + "progress", this.newProgressHandler(id, worker, onProgress), (err) => { })

		// Now start the async sim
		const resultData = await worker.doApiCall('bulkSimAsync', BulkSimRequest.toBinary(request), id, signal);
		const result = ProgressMetrics.fromBinary(resultData)
		const resultJson = BulkSimResult.toJson(result.finalBulkResult!) as any;
		console.log('bulk sim result: ' + JSON.stringify(resultJson));
		return result.finalBulkResult!;
	}

	// quiet skips logging the request and result, for callers that run many sims (the batch sim).
	// Aborting signal fails the call with SimCancelledError right away. The local app's server then
	// stops the sim; a wasm worker can't be interrupted, so it must be terminated (see Sim.cancelRaidSim).
	async raidSimAsync(request: RaidSimRequest, onProgress: Function, options?: { quiet?: boolean, signal?: AbortSignal }): Promise<RaidSimResult> {
		const quiet = options?.quiet ?? false;
		if (!quiet) {
			console.log('Raid sim request: ' + RaidSimRequest.toJsonString(request));
		}
		const worker = this.getLeastBusyWorker();
		const id = worker.makeTaskId();
		// Add handler for the progress events
		worker.addPromiseFunc(id + "progress", this.newProgressHandler(id, worker, onProgress), (err) => { })

		// Now start the async sim
		const resultData = await worker.doApiCall('raidSimAsync', RaidSimRequest.toBinary(request), id, options?.signal);
		const result = ProgressMetrics.fromBinary(resultData)

		if (!quiet) {
			// Don't print the logs because it just clogs the console.
			const resultJson = RaidSimResult.toJson(result.finalRaidResult!) as any;
			delete resultJson!['logs'];
			console.log('Raid sim result: ' + JSON.stringify(resultJson));
		}
		return result.finalRaidResult!;
	}

	// Multi-core batch sim: every combination of a batch, which the UI then sims over all workers.
	async bulkSimCandidates(request: BulkSimRequest): Promise<BulkSimCandidatesResult> {
		const result = await this.makeApiCall('bulkSimCandidates', BulkSimRequest.toBinary(request));
		return BulkSimCandidatesResult.fromBinary(result);
	}

	// Multi-core: split one sim into one sim per worker, and merge their results afterwards.
	async raidSimRequestSplit(request: RaidSimRequestSplitRequest): Promise<RaidSimRequestSplitResult> {
		const result = await this.makeApiCall('raidSimRequestSplit', RaidSimRequestSplitRequest.toBinary(request));
		return RaidSimRequestSplitResult.fromBinary(result);
	}

	async raidSimResultCombination(request: RaidSimResultCombinationRequest): Promise<RaidSimResult> {
		const result = await this.makeApiCall('raidSimResultCombination', RaidSimResultCombinationRequest.toBinary(request));
		return RaidSimResult.fromBinary(result);
	}

	// Multi-core stat weights: get the individual sims to run, then compute the weights from their results.
	async statWeightRequests(request: StatWeightsRequest): Promise<StatWeightRequestsData> {
		const result = await this.makeApiCall('statWeightRequests', StatWeightsRequest.toBinary(request));
		return StatWeightRequestsData.fromBinary(result);
	}

	async statWeightCompute(request: StatWeightsCalcRequest): Promise<StatWeightsResult> {
		const result = await this.makeApiCall('statWeightCompute', StatWeightsCalcRequest.toBinary(request));
		return StatWeightsResult.fromBinary(result);
	}

	newProgressHandler(id: string, worker: SimWorker, onProgress: Function): (progressData: any) => void {
		return (progressData: any) => {
			var progress = ProgressMetrics.fromBinary(progressData);
			onProgress(progress);
			// If we are done, stop adding the handler.
			if (progress.finalRaidResult != null || progress.finalWeightResult != null) {
				return;
			}

			worker.addPromiseFunc(id + "progress", this.newProgressHandler(id, worker, onProgress), (err) => { });
		};
	}
}

class SimWorker {
	numTasksRunning: number;
	private taskIdsToPromiseFuncs: Record<string, [(result: any) => void, (error: any) => void]>;
	private worker: Worker;
	private onReady: Promise<void>;
	private wasm: boolean = false;
	private retired: boolean = false;
	private terminated: boolean = false;
	private rejectReady: ((error: any) => void) | null = null;

	constructor() {
		this.numTasksRunning = 0;
		this.taskIdsToPromiseFuncs = {};
		this.worker = new window.Worker(SIM_WORKER_URL);

		let resolveReady: (() => void) | null = null;
		this.onReady = new Promise((_resolve, _reject) => {
			resolveReady = _resolve;
			this.rejectReady = _reject;
		});
		// Nothing may be waiting on a worker terminated before it loaded.
		this.onReady.catch(() => {});

		this.worker.onmessage = event => {
			if (event.data.msg == 'ready') {
				this.wasm = !!event.data.isWasm;
				this.worker.postMessage({ msg: 'setID', id: '1' });
				resolveReady!();
			} else if (event.data.msg == 'idconfirm') {
				// Do nothing
			} else {
				const id: string = event.data.id;
				if (!this.taskIdsToPromiseFuncs[id]) {
					console.warn('Unrecognized result id: ' + id);
					return;
				}

				const promiseFuncs = this.taskIdsToPromiseFuncs[id];
				delete this.taskIdsToPromiseFuncs[id];
				// Progress updates belong to a task that is still running.
				if (!id.endsWith('progress')) {
					this.numTasksRunning--;
				}

				promiseFuncs[0](event.data.outputData);

				if (this.retired && this.numTasksRunning <= 0) {
					this.worker.terminate();
				}
			}
		};
	}

	async isWasm(): Promise<boolean> {
		await this.onReady;
		return this.wasm;
	}

	// Stops the worker now, even mid-sim, and fails everything waiting on it.
	terminate() {
		if (this.terminated) {
			return;
		}
		this.terminated = true;
		this.worker.terminate();
		this.rejectReady?.(new SimCancelledError());
		const pending = this.taskIdsToPromiseFuncs;
		this.taskIdsToPromiseFuncs = {};
		this.numTasksRunning = 0;
		Object.values(pending).forEach(([_resolve, reject]) => reject(new SimCancelledError()));
	}

	// Called when the pool shrinks: terminate now if idle, otherwise once the running tasks finish.
	retire() {
		this.retired = true;
		if (this.numTasksRunning <= 0) {
			this.worker.terminate();
		}
	}

	addPromiseFunc(id: string, callback: (result: any) => void, onError: (error: any) => void) {
		this.taskIdsToPromiseFuncs[id] = [callback, onError];
	}

	makeTaskId(): string {
		let id = '';
		const characters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
		for (let i = 0; i < 16; i++) {
			id += characters.charAt(Math.floor(Math.random() * characters.length));
		}
		return id;
	}

	async doApiCall(requestName: string, request: Uint8Array, id: string, signal?: AbortSignal): Promise<Uint8Array> {
		if (this.terminated || signal?.aborted) {
			throw new SimCancelledError();
		}
		this.numTasksRunning++;
		await this.onReady;
		if (this.terminated) {
			throw new SimCancelledError();
		}
		if (signal?.aborted) {
			this.numTasksRunning--;
			throw new SimCancelledError();
		}

		if (!id) {
			id = this.makeTaskId();
		}
		const taskId = id;
		const taskPromise = new Promise<Uint8Array>((resolve, reject) => {
			this.taskIdsToPromiseFuncs[taskId] = [resolve, reject];

			this.worker.postMessage({
				msg: requestName,
				id: taskId,
				inputData: request,
			});
		});
		if (!signal) {
			return await taskPromise;
		}
		const onAbort = () => this.cancelTask(taskId);
		signal.addEventListener('abort', onAbort);
		try {
			return await taskPromise;
		} finally {
			signal.removeEventListener('abort', onAbort);
		}
	}

	// Fails a running task with SimCancelledError and drops its progress updates. The local app's
	// net worker also has the server stop the sim; a wasm sim keeps running until terminated.
	private cancelTask(id: string) {
		const promiseFuncs = this.taskIdsToPromiseFuncs[id];
		if (!promiseFuncs) {
			return;
		}
		delete this.taskIdsToPromiseFuncs[id];
		delete this.taskIdsToPromiseFuncs[id + 'progress'];
		this.numTasksRunning--;
		if (!this.wasm) {
			this.worker.postMessage({ msg: 'abort', id: id });
		}
		promiseFuncs[1](new SimCancelledError());

		if (this.retired && this.numTasksRunning <= 0) {
			this.worker.terminate();
		}
	}
}
