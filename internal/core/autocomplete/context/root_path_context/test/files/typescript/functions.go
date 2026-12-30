// 测试夹具：functions.ts 的源码内容（原 TS 夹具文件，供解析与定义跳转测试使用）。

// 来源：core/autocomplete/context/root-path-context/test/files/typescript/functions.ts
package typescript

// Functions 是夹具文件 functions.ts 的原始内容。
const Functions = `// @ts-nocheck

function getAddress(person: Person): Address {
  // TODO
}

function getFirstAddress(people: Person[]): Address {
  // TODO
}

function logPerson(person: Person) {
  // TODO
}

function getHardcodedAddress(): Address {
  // TODO
}

function getAddresses(people: Person[]): Address[] {
  // TODO
}

function logPersonWithAddress(person: Person<Address>): Person<Address> {
  // TODO
}

function logPersonOrAddress(person: Person | Address): Person | Address {
  // TODO
}

function logPersonAndAddress(person: Person, address: Address) {
  // TODO
}
`
