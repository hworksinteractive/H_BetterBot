import { appMicrophone, inWindowsApp } from './windowsApp';
import worklet from './microphone.worklet.js?url&no-inline';

export interface Listener {
	/** How to close the microphone, from the moment there is something to close, often before the first sound. */
	opening: (close: () => void) => void;
	/** 16-bit mono sound at 16 kHz, 40 ms at a time. */
	hear: (sound: ArrayBuffer) => void;
	/** The microphone went away by itself, with a sentence for the user. */
	lost: (why: string) => void;
}

/** A browser gives the microphone to https pages only; the Windows app has its own way to it. */
export const canListen = inWindowsApp || !!navigator.mediaDevices?.getUserMedia;

const WHY: Record<string, string> = {
	NotAllowedError: 'The browser does not let this page use the microphone. Allow it beside the address, then turn on Talk again.',
	NotFoundError: 'No microphone found.',
	NotReadableError: 'The microphone is in use by another program.'
};

/** Opens the microphone. Fails with a sentence for the user. */
export async function openMicrophone(listener: Listener): Promise<void> {
	if (inWindowsApp) return appMicrophone(listener);
	// loudness and echo are the robot's job, which knows what it plays
	const audio = { channelCount: 1, noiseSuppression: true, echoCancellation: false, autoGainControl: false };
	let stream: MediaStream;
	try {
		stream = await navigator.mediaDevices.getUserMedia({ audio });
	} catch (e) {
		throw new Error(WHY[(e as DOMException).name] ?? 'The microphone could not be opened.');
	}
	const context = new AudioContext();
	const close = () => {
		for (const track of stream.getTracks()) track.stop();
		if (context.state !== 'closed') void context.close();
	};
	listener.opening(close);
	try {
		await context.audioWorklet.addModule(worklet);
		await context.resume();
		const node = new AudioWorkletNode(context, 'microphone');
		node.port.onmessage = ({ data }) => listener.hear(data);
		// it plays nothing, but a browser runs only what leads to the speakers
		context.createMediaStreamSource(stream).connect(node).connect(context.destination);
	} catch {
		close();
		throw new Error('This browser cannot use the microphone here.');
	}
	stream.getAudioTracks()[0].onended = () => listener.lost('The microphone was disconnected.');
}
