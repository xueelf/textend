import { $, argv, fileURLToPath, pathToFileURL, write } from 'bun';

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
