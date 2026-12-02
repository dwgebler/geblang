import { isIPv6 } from 'net';

function wslUncToPosix(p: string): string | undefined {
    const match = /^\\\\wsl(?:\$|\.localhost)?\\[^\\]+\\(.+)$/.exec(p);
    return match ? '/' + match[1].replace(/\\/g, '/') : undefined;
}

export function resolveExecutablePath(raw: string): string {
    return wslUncToPosix(raw) ?? raw;
}

export function toWslPath(p: string): string {
    const unc = wslUncToPosix(p);
    if (unc) {
        return unc;
    }
    const drive = /^([a-zA-Z]):[\\/]?(.*)$/.exec(p);
    if (drive) {
        const rest = drive[2].replace(/\\/g, '/');
        const mount = `/mnt/${drive[1].toLowerCase()}`;
        return rest ? `${mount}/${rest}` : mount;
    }
    return p;
}

export function usesWsl(executable: string, mode: string, platform: NodeJS.Platform): boolean {
    if (mode === 'wsl') {
        return true;
    }
    if (mode === 'native') {
        return false;
    }
    return platform === 'win32' && resolveExecutablePath(executable).startsWith('/');
}

export interface BuildInvocation {
    command: string;
    args: string[];
    cwd?: string;
}

export function buildInvocation(executable: string, folder: string, entry: string, output: string, useWsl: boolean): BuildInvocation {
    if (!entry.trim() || !output.trim()) {
        throw new Error('Entry module and output path are required.');
    }
    const outputPath = useWsl ? toWslPath(output.trim()).replace(/\\/g, '/') : output.trim();
    const args = ['build', '--entry', entry.trim(), '--out', outputPath];
    if (useWsl) {
        return { command: 'wsl.exe', args: ['--cd', toWslPath(folder), '-e', resolveExecutablePath(executable), ...args] };
    }
    return { command: executable, args, cwd: folder };
}

function isUnspecifiedAddress(value: string): boolean {
    const bare = value.replace(/^\[(.*)\]$/, '$1').replace(/%.*$/, '').toLowerCase();
    if (bare === '0.0.0.0') {
        return true;
    }
    if (!isIPv6(bare)) {
        return false;
    }
    const groups = bare.split(':').filter(group => group !== '');
    if (groups.length > 0 && groups[groups.length - 1].includes('.')) {
        if (groups.pop() !== '0.0.0.0') {
            return false;
        }
        if (groups.length > 0 && groups[groups.length - 1] === 'ffff') {
            groups.pop();
        }
    }
    return groups.every(group => /^0+$/.test(group));
}

export function serverHostError(host: string): string | undefined {
    const trimmed = host.trim();
    if (!trimmed) {
        return 'geblang.serverHost is empty; set it to a concrete interface address such as 127.0.0.1.';
    }
    if (isUnspecifiedAddress(trimmed)) {
        return `geblang.serverHost "${host}" is a wildcard address that listens on every interface; set it to a concrete interface address such as 127.0.0.1.`;
    }
    return undefined;
}
