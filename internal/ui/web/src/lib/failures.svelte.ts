/** What the page asked the server for and did not get. A page that handles
 *  its own errors never gets here: these are the ones nobody caught, which
 *  used to leave a loading outline on the screen for good. */
class Failures {
	message = $state('');
	/** Grows with each "try again": the page is drawn anew. */
	round = $state(0);
	#path = '';

	add(path: string, message: string) {
		this.#path = path;
		this.message = message;
	}
	/** An answer for the same thing (a page that asks again by itself) ends it. */
	answered(path: string) {
		if (this.message && path === this.#path) this.clear();
	}
	clear() {
		this.message = '';
		this.#path = '';
	}
	retry() {
		this.clear();
		this.round++;
	}
}

export const failures = new Failures();
