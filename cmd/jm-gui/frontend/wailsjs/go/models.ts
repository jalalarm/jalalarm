export namespace jm {
	
	export class Host {
	    name: string;
	    ssh: string;
	    jm?: string;
	    home?: string;
	
	    static createFrom(source: any = {}) {
	        return new Host(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ssh = source["ssh"];
	        this.jm = source["jm"];
	        this.home = source["home"];
	    }
	}

}

export namespace main {
	
	export class HostView {
	    name: string;
	    ssh?: string;
	    jm?: string;
	    home?: string;
	    local: boolean;
	    connected: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new HostView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ssh = source["ssh"];
	        this.jm = source["jm"];
	        this.home = source["home"];
	        this.local = source["local"];
	        this.connected = source["connected"];
	        this.error = source["error"];
	    }
	}
	export class Session {
	    host: string;
	    feature: string;
	    session: string;
	    window: string;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.feature = source["feature"];
	        this.session = source["session"];
	        this.window = source["window"];
	    }
	}

}

