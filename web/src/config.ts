/** 运行期开关：默认请求真实后端；显式 VITE_USE_MOCK=true 时用契约样例。 */
const rawMock = import.meta.env.VITE_USE_MOCK;

export const USE_MOCK = rawMock === 'true';

/** 每页条数，按 docs/04 与 A-08 默认值；Mock 与真实请求共用。 */
export const PAGE_SIZE = 50;

export const APP_VERSION = '0.1.0';
