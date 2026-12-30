// 测试夹具：arrowFunctions.ts 的源码内容（原 TS 夹具文件，供解析与定义跳转测试使用）。

// 来源：core/autocomplete/context/root-path-context/test/files/typescript/arrowFunctions.ts
package typescript

// ArrowFunctions 是夹具文件 arrowFunctions.ts 的原始内容。
const ArrowFunctions = `// @ts-nocheck

const getAddress = (person: Person): Address => {
  // TODO
};

const logPerson = (person: Person) => {
  // TODO
};

const getHardcodedAddress = (): Address => {
  // TODO
};

const getAddresses = (people: Person[]): Address[] => {
  // TODO
};

const logPersonWithAddres = (person: Person<Address>): Person<Address> => {
  // TODO
};

const logPersonOrAddress = (person: Person | Address): Person | Address => {
  // TODO
};

const logPersonAndAddress = (person: Person, address: Address) => {
  // TODO
};
`
