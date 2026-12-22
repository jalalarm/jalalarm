export namespace main {
	
	export class Session {
	    feature: string;
	    session: string;
	    window: string;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.feature = source["feature"];
	        this.session = source["session"];
	        this.window = source["window"];
	    }
	}

}

