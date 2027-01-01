// The robot's live picture is one answer that never ends: JPEG after JPEG, each with a few header lines in front. One of
// them, "X-Frame-Time: <milliseconds since 1970>", says when the robot took it.

const LARGEST = 512 * 1024;

/** Hands over every complete picture and when it was taken (0 when the robot doesn't say). Returns when the stream ends. */
export async function readPictures(stream: ReadableStream<Uint8Array>, each: (picture: Blob, takenAt: number) => void) {
	const reader = stream.getReader();
	const picture = new Uint8Array(LARGEST);
	let size = 0; // 0 = between two pictures
	let headers = '';
	let takenAt = 0;
	let previous = 0;
	for (;;) {
		const { value, done } = await reader.read();
		if (done) return;
		for (const byte of value) {
			if (size > 0) {
				if (size === LARGEST) throw new Error('picture too large');
				picture[size++] = byte;
				if (previous === 0xff && byte === 0xd9) {
					each(new Blob([picture.slice(0, size)], { type: 'image/jpeg' }), takenAt);
					size = 0;
				}
			} else if (previous === 0xff && byte === 0xd8) {
				picture.set([0xff, 0xd8]);
				size = 2;
				takenAt = Number(/X-Frame-Time:\s*(\d+)/i.exec(headers)?.[1] ?? 0);
				headers = '';
			} else if (headers.length < 512) {
				headers += String.fromCharCode(byte);
			}
			previous = byte;
		}
	}
}
