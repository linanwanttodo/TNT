// 测试夹具：classes.ts 的源码内容（原 TS 夹具文件，供解析与定义跳转测试使用）。

// 来源：core/autocomplete/context/root-path-context/test/files/typescript/classes.ts
package typescript

// Classes 是夹具文件 classes.ts 的原始内容。
const Classes = `// @ts-nocheck

class Group extends BaseClass {}

class Group implements FirstInterface {}

class Group extends BaseClass implements FirstInterface, SecondInterface {}

class Group extends BaseClass<User> implements FirstInterface<User> {}
`
