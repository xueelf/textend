import { $, argv, file, fileURLToPath, Glob, gunzipSync, gzipSync, pathToFileURL, write } from 'bun';

import config from '../mygo.json' with { type: 'json' };
import { collectLicenses } from './licenses.ts';

interface GoEnvironment {
  GOOS: string;
  GOARCH: string;
  GOHOSTOS: string;
  GOHOSTARCH: string;
  GOROOT: string;
  GOVERSION: string;
}

const root = fileURLToPath(new URL('..', import.meta.url));
const output = root + config.out;
const work = `${output}/.package-${crypto.randomUUID()}`;

$.cwd(root);

const go: GoEnvironment = await $`go env -json`.json();
const [platform = `${go.GOOS}/${go.GOARCH}`, ...args] = argv.slice(2);
const { destination, flags } = parseBuildOptions(args);

// 工具在宿主机运行，只有许可扫描和应用编译使用目标平台。
const env = {
  ...import.meta.env,
  GOOS: go.GOHOSTOS,
  GOARCH: go.GOHOSTARCH,
  GOROOT: go.GOROOT,
  GOFLAGS: '-tags=mygo_nowebview',
  CGO_ENABLED: '0',
  MYGO_INSPECTOR: '0',
};
$.env(env);

// 临时项目只包含配置和资源。即使构建中断，也不会在源码目录留下生成文件。
await $`mkdir -p ${work}`;

try {
  await $`cp -R resources ${work}/resources`;

  const licenses = await collectLicenses({ platform, output, work, env, goVersion: go.GOVERSION });
  const project = {
    ...config,
    main: root,
    out: destination,
    resources: [...config.resources.map(path => root + path), licenses],
  };

  await write(`${work}/mygo.json`, JSON.stringify(project));
  await $`go tool mygo build ${flags} -platform ${platform} ${work}`;

  if (platform.startsWith('linux/')) {
    await bundleLinuxInstaller(`${destination}/${platform.replace('/', '-')}`);
  }
} finally {
  await $`rm -rf ${work}`;
}

// 提前解析 -o，避免 MyGo 把相对路径解析到构建后会被清理的临时项目中。
function parseBuildOptions(args: string[]) {
  let destination = output;
  const flags: string[] = [];
  const options = args.values();

  for (const flag of options) {
    const match = flag.match(/^--?o(?:=(.*))?$/);

    if (!match) {
      flags.push(flag);
      continue;
    }
    const path = match[1] ?? options.next().value;

    if (!path) {
      throw new Error('Missing output directory for -o');
    }
    destination = fileURLToPath(pathToFileURL(path));
  }
  return { destination, flags };
}

// MyGo 在压缩包生成后才写出 install.sh。直接追加到原始 tar，保留文件权限和目录结构。
async function bundleLinuxInstaller(directory: string) {
  const [archive] = new Glob('*.tar.gz').scanSync({ cwd: directory, absolute: true });

  if (!archive) {
    throw new Error(`Missing Linux archive in ${directory}`);
  }
  const tar = `${work}/textend.tar`;

  await write(tar, gunzipSync(await file(archive).bytes()));
  await $`tar -rf ${tar} -C ${directory} install.sh`;
  await write(archive, gzipSync(await file(tar).bytes()));
}
