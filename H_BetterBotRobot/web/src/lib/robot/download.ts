/**
 * Saves a picture or video as a download named "H Better Bot <date time>": the Windows app puts those into Pictures and
 * Videos, a plain browser into its download folder.
 */
export function download(file: Blob, extension: string) {
	const d = new Date();
	const two = (n: number) => String(n).padStart(2, '0');
	const day = [d.getFullYear(), two(d.getMonth() + 1), two(d.getDate())].join('-');
	const time = [two(d.getHours()), two(d.getMinutes()), two(d.getSeconds())].join('.');
	const link = document.createElement('a');
	link.href = URL.createObjectURL(file);
	link.download = `H Better Bot ${day} ${time}.${extension}`;
	link.click();
	setTimeout(() => URL.revokeObjectURL(link.href), 10000);
}
